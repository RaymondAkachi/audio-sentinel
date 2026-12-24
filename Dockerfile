FROM golang:1.22-bookworm AS builder
WORKDIR /src
RUN apt-get update && apt-get install -y --no-install-recommends gcc ca-certificates && rm -rf /var/lib/apt/lists/*
COPY go.mod go.sum ./
RUN go mod download
COPY . .
RUN CGO_ENABLED=1 go build -o /bin/audio-sentinel ./cmd/sentinel

FROM debian:bookworm-slim
RUN apt-get update && apt-get install -y --no-install-recommends ca-certificates && rm -rf /var/lib/apt/lists/*
WORKDIR /app
COPY --from=builder /bin/audio-sentinel /usr/local/bin/audio-sentinel
COPY web ./web
EXPOSE 8080
ENV AUDIO_SENTINEL_DB=/data/db.sqlite3
VOLUME ["/data"]
ENTRYPOINT ["audio-sentinel", "serve", "-addr", "0.0.0.0:8080"]
