# syntax=docker/dockerfile:1

# ---- build ----
FROM golang:1.26-alpine AS builder
WORKDIR /src

RUN apk add --no-cache git ca-certificates

COPY go.mod go.sum ./
RUN go mod download

COPY . .

# Static-ish binary for alpine
RUN CGO_ENABLED=0 GOOS=linux go build -trimpath -ldflags="-s -w" -o /out/server ./cmd

# ---- run ----
FROM alpine:3.21
WORKDIR /app

RUN apk add --no-cache ca-certificates tzdata \
  && adduser -D -H -u 10001 appuser

COPY --from=builder /out/server /app/server

USER appuser
EXPOSE 1323

# DATABASE_URL and other secrets come from runtime env (e.g. Neon).
# Do not bake secrets into the image.
ENV PORT=1323

ENTRYPOINT ["/app/server"]
