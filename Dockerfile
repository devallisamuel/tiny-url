# Stage 1: Build the binary
FROM golang:1.27 AS builder

WORKDIR /src

# Copy dependency files first to leverage Docker layer caching
COPY go.mod go.sum ./
RUN go mod download

# Copy source code and build a static binary
COPY . .
RUN CGO_ENABLED=0 GOOS=linux go build -trimpath -ldflags="-s -w" -o /app/server .

# Stage 2: Minimal runtime image
FROM gcr.io/distroless/static-debian12:nonroot

COPY --from=builder /app/server /server

# Runs as non-root user (UID 65532) by default
USER nonroot:nonroot
EXPOSE 8080
ENTRYPOINT ["/server"]
