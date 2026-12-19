package main

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/json"
	"errors"
	"log"
	"net/http"
	"net/url"
	"os"

	"github.com/lib/pq"
)

const (
	codeLength   = 7
	maxBodyBytes = 4096
	// Postgres error code for a broken unique constraint.
	uniqueViolation = "23505"
)

type shortenRequest struct {
	URL string `json:"url"`
}

type shortenResponse struct {
	ShortCode string `json:"short_code"`
}

func main() {
	db, err := sql.Open("postgres", os.Getenv("DATABASE_URL"))
	if err != nil {
		log.Fatal(err)
	}
	defer db.Close()

	if err := db.Ping(); err != nil {
		log.Fatal(err)
	}

	http.HandleFunc("GET /url/{code}", redirectHandler(db))
	http.HandleFunc("POST /api/urls", shortenHandler(db))
	log.Fatal(http.ListenAndServe(":8080", nil))
}

func redirectHandler(db *sql.DB) http.HandlerFunc {
	return func(w http.ResponseWriter, req *http.Request) {
		code := req.PathValue("code")

		var longURL string
		err := db.QueryRowContext(req.Context(),
			"SELECT url FROM url_shortener WHERE short_code = $1",
			code,
		).Scan(&longURL)

		if errors.Is(err, sql.ErrNoRows) {
			http.NotFound(w, req)
			return
		}
		if err != nil {
			log.Printf("looking up %q: %v", code, err)
			http.Error(w, "internal server error", http.StatusInternalServerError)
			return
		}

		http.Redirect(w, req, longURL, http.StatusFound)
	}
}

func shortenHandler(db *sql.DB) http.HandlerFunc {
	return func(w http.ResponseWriter, req *http.Request) {
		var body shortenRequest
		req.Body = http.MaxBytesReader(w, req.Body, maxBodyBytes)
		if err := json.NewDecoder(req.Body).Decode(&body); err != nil {
			http.Error(w, "invalid JSON body", http.StatusBadRequest)
			return
		}
		if !isWebURL(body.URL) {
			http.Error(w, "url must be an absolute http or https URL", http.StatusBadRequest)
			return
		}

		code, created, err := saveURL(req.Context(), db, body.URL)
		if err != nil {
			log.Printf("saving %q: %v", body.URL, err)
			http.Error(w, "internal server error", http.StatusInternalServerError)
			return
		}

		w.Header().Set("Content-Type", "application/json")
		if created {
			w.WriteHeader(http.StatusCreated)
		}
		if err := json.NewEncoder(w).Encode(shortenResponse{ShortCode: code}); err != nil {
			log.Printf("writing response: %v", err)
		}
	}
}

func isWebURL(raw string) bool {
	u, err := url.ParseRequestURI(raw)
	return err == nil && (u.Scheme == "http" || u.Scheme == "https") && u.Host != ""
}

// saveURL returns the short code for longURL, creating one if the URL is new.
func saveURL(ctx context.Context, db *sql.DB, longURL string) (code string, created bool, err error) {
	// Retry in case a new random code is already taken.
	for range 5 {
		// ON CONFLICT makes two requests for the same URL end up with one code.
		err = db.QueryRowContext(ctx,
			`INSERT INTO url_shortener (url, short_code) VALUES ($1, $2)
			 ON CONFLICT (url) DO NOTHING
			 RETURNING short_code`,
			longURL, rand.Text()[:codeLength],
		).Scan(&code)

		if err == nil {
			return code, true, nil
		}
		if errors.Is(err, sql.ErrNoRows) {
			err = db.QueryRowContext(ctx,
				"SELECT short_code FROM url_shortener WHERE url = $1",
				longURL,
			).Scan(&code)
			return code, false, err
		}

		var pqErr *pq.Error
		if !errors.As(err, &pqErr) || pqErr.Code != uniqueViolation {
			return "", false, err
		}
	}
	return "", false, err
}
