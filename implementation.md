
Step 1: In-memory API (no database yet)

- Goal: POST /api/urls returns a short code, and GET /{code} redirects to the original URL. Data lives in a map.
- Learn:
  - net/http, http.NewServeMux, r.PathValue("code")
  - Reading and writing JSON with encoding/json
  - http.Redirect with http.StatusFound (302)
  - net/url.ParseRequestURI to check URLs
  - crypto/rand to generate codes
  - sync.RWMutex, because handlers run at the same time and a plain map isn't safe for that. Ask yourself why.
- Design tip: put storage behind an interface:
type Store interface {
    Save(ctx context.Context, code, longURL string) error
    Get(ctx context.Context, code string) (string, error)
}
  In Step 3 you'll swap the map for Postgres without touching the handlers. That's the main lesson of this step.
- Done when: curl -X POST -d '{"url":"https://go.dev"}' localhost:8080/api/urls returns a code, and opening localhost:8080/<code> in a browser takes you to go.dev.

Step 2: Tests

- Learn:
  - testing and net/http/httptest (httptest.NewRecorder)
  - Table-driven tests
- Test: an invalid URL returns 400, an unknown code returns 404, and a valid code returns 302 with the right Location header.
- Done when: go test ./... passes.

Step 3: Postgres

- Goal: your Store interface gets a second implementation backed by Postgres.
- Learn:
  - Running Postgres with docker compose
  - The github.com/jackc/pgx/v5 driver and pgxpool
  - SQL migrations with golang-migrate
  - Reading the connection string from an environment variable
  - Handling a unique-constraint violation, which tells you a code is already taken so you generate a new one
- Done when: a short link still works after you restart the app.

Step 4: Project layout and polish

- Layout: cmd/api/main.go, internal/shortener, internal/store.
- Learn:
  - Structured logging with log/slog
  - A /healthz endpoint
  - Graceful shutdown with signal.NotifyContext and server.Shutdown
  - Configuration from environment variables

Step 5: Docker

- Goal: a multi-stage Dockerfile that builds with the golang image and runs on distroless or scratch. Go compiles to a single binary, so the final image is tiny.
- Done when: docker compose up starts both the app and the database.

Step 6: GitHub Actions, part 1 (CI)

- Goal: on every push or pull request, run go vet, go test against Postgres running as a service container, and build the Docker image.

Step 7: Terraform on Azure

- Learn:
  - Providers, resources, variables and outputs
  - Remote state: create one storage account by hand to hold it
  - The azurerm resources: resource group, PostgreSQL Flexible Server, Container Registry, and Container App plus its environment
- Run terraform plan and terraform apply from your laptop first.

Step 8: GitHub Actions, part 2 (deploy)

- Goal: GitHub logs in to Azure with OIDC, which uses short-lived tokens so no Azure passwords are stored. On merge to main: build, push the image, terraform apply, run migrations, deploy, then smoke test.

---

How I can help along the way:
- Ask "explain X" for a concept.
- Ask "give me a hint" when you're stuck. I'll nudge rather than solve.
- Ask "review my code" when you finish a step. I'll read your files and point out bugs and Go conventions.

Before you start Step 1, think about one question: what should happen if two people shorten the exact same URL? Should they get the same code or different ones? There's no wrong answer, but your choice changes the database design in Step 3.

Baked for 24s · done 12:51 PM

❯ i would need all of these
  How you  can help along the way:
  - Ask "explain X" for a concept.
  - Ask "give me a hint" when you're stuck. I'll nudge rather than solve.
  - Ask "review my code" when you
    finish a step. I'll read your files and point out bugs and Go conventions.

  for step 1.  i will return the same code. i want to cache with redis

  Wrote 2 memories

Both are good choices. I've saved them, along with your choice to use all three ways of getting help. Here's how each one affects the plan.

Returning the same code

In Step 1 (in-memory):
- One map is no longer enough, because you need to look things up in both directions: code → URL for redirects, and URL → code to find duplicates.
- That means two maps, or one struct that holds both.
- Your Store interface needs one more method. Think about what it should be called and what it returns when nothing is found.

A trap to think about now: two requests for the same URL arrive at the same moment. Both check, both see "no code yet", and both create a new one. Now one URL has two codes.
- In memory, the fix is about where you take the lock. Ask yourself whether the check and the insert must happen under the same lock.
- In Step 3 you'll hit the same problem in Postgres, and the answer there is a database constraint rather than a mutex.

Something to check now for Step 3: you'll want the long_url column to be unique. Look up the maximum size of a Postgres btree index entry, then compare it with how long a URL can be. That will push you toward an extra column. Work out what it should contain.

Redis: add it after Postgres, not in Step 1

A cache only makes sense when something slower sits behind it. In Step 1 your map is the fast storage, so there's nothing to cache yet. I'm adding a new step:

Step 3.5: Redis cache

- Goal: GET /{code} checks Redis first. If the code is there (a cache hit), redirect straight away. If not (a miss), read from Postgres, save the result in Redis, then redirect. This is called the cache-aside pattern.
- Learn:
  - The github.com/redis/go-redis/v9 client
  - SET with a TTL (an expiry time)
  - The redis.Nil error, which is how go-redis tells you a key doesn't exist
  - Adding Redis to docker compose
- Design question: try wrapping your Postgres store in a CachedStore that implements the same Store interface. If your handlers don't change at all, the interface from Step 1 did its job.
- Questions to think about:
  a. Short links never change after they're created, so cache invalidation (deciding when cached data is stale) is easy here. Why?
  b. What should happen when Redis is down? Should the redirect fail, or fall back to Postgres?
  c. Someone hits /doesnotexist 10,000 times. Every request misses the cache and goes to Postgres. Look up negative caching.
  d. Is it worth caching URL → code for the create path too, or is that rare enough to skip?
- Done when: the first visit to a code shows a database query in your logs, and the second visit doesn't.

Later effect on Azure: in Step 7 you'll add an Azure cache resource to Terraform, either Azure Cache for Redis or the newer Azure Managed Redis. Even the smallest tier costs roughly $15–20/month, so you might enable it only when you need it. A Terraform variable that switches it on or off is a good exercise for that step.

---

