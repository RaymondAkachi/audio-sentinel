# audio-sentinel

Real-time audio fingerprinting and stream monitoring — a Shazam-inspired Go service that registers audio references, then continuously detects when those signatures appear in live audio, pushing matches over WebSocket to a dashboard.

> Inspired by [song-find](https://github.com/RaymondAkachi/song-find) — a Shazam clone that fingerprints audio via FFT spectrograms and hash-based matching. audio-sentinel takes the same fingerprinting core and re-targets it at **real-time stream monitoring**: watch multiple audio sources, get instant detection alerts, and view history through a web dashboard.

## Features

- **Audio fingerprinting** — FFT → spectrogram → peak extraction → time-invariant hash addresses (anchor freq + target freq + delta time)
- **Register audio** — fingerprint WAV files and store them in SQLite with metadata
- **Match audio** — fingerprint a clip and find the best matching registered song, scored by relative-timing consistency
- **HTTP REST API** — `/api/songs`, `/api/watch`, `/api/detections`, `/api/stats`, `/api/streams`, `POST /api/detect`, `POST /api/watch`, `DELETE /api/watch/{id}`, `DELETE /api/streams/{id}`
- **WebSocket push** — `/ws` broadcasts live detection events to connected dashboard clients
- **Stream watcher** — per-source goroutines: ffmpeg ingest → sliding-window fingerprint → watchlist match → detection + WS broadcast
- **Web dashboard** — vanilla-JS UI at `/` showing live detections, registered songs, watchlist, streams, and stats
- **Docker-ready** — multi-stage build, `docker-compose` with named volume for persistence

## Quick Start

### Native (Go)

```bash
git clone https://github.com/<your-username>/audio-sentinel.git
cd audio-sentinel

# Build
go build -o audio-sentinel ./cmd/sentinel

# Register a song
./audio-sentinel add /path/to/song.wav

# Match a clip against the store
./audio-sentinel find /path/to/clip.wav

# Start the HTTP + WebSocket server
./audio-sentinel serve -addr :8080

# Open the dashboard
open http://localhost:8080
```

### Docker

```bash
docker-compose up --build
# Visit http://localhost:8080
```

Data persists in the `sentinel-data` Docker volume.

## CLI Commands

| Command | Description |
|---------|-------------|
| `add <path>` | Fingerprint and register a WAV file in the store |
| `find <path>` | Fingerprint a file and match against registered songs |
| `serve [-addr <host:port>]` | Start HTTP + WebSocket server (default `:8080`) |
| `watch` | List watchlist entries |
| `watch-add <title> <artist> <path>` | Add a watchlist entry from a WAV file |
| `watch-rm <id>` | Remove a watchlist entry by id |
| `stats` | Show store statistics (songs, fingerprints, detections) |
| `erase [db\|all]` | Clear the store (placeholder) |

Environment variable `AUDIO_SENTINEL_DB` sets the SQLite path (default: `data/db.sqlite3`).

## API

### `GET /api/stats`
Store counts.
```json
{"songs":3,"fingerprints":30,"detections":0}
```

### `GET /api/songs`
List registered songs.
```json
[{"ID":123,"Title":"song_a","Artist":"","YouTubeID":"","Key":"song_a---"}]
```

### `GET /api/watch`
List watchlist entries.

### `POST /api/watch`
Add a watchlist entry from PCM samples.
```json
{"title":"song","artist":"artist","samples":[0.01,-0.02,...],"sample_rate":44100}
```

### `DELETE /api/watch/{id}`
Remove a watchlist entry by id.

### `GET /api/streams`
List watched streams.

### `POST /api/streams`
Add a stream to watch.
```json
{"url":"http://example.com/stream","name":"my-stream"}
```

### `DELETE /api/streams/{id}`
Stop watching a stream by id.

### `GET /api/detections?limit=50`
Recent detection history, newest first.

### `POST /api/detect`
Send PCM samples for live detection.
```json
{"samples":[0.01,-0.02,...],"sample_rate":44100,"source":"mic-1"}
```
Returns the top matches and records the top hit as a detection.

### `WS /ws`
Receives JSON detection events in real time:
```json
{"type":"detection","data":{"id":1,"song_id":123,"title":"song_a","artist":"","score":5,"source":"mic-1","detected_at":"15:04:05"}}
```

## How It Works

1. **Ingest** — PCM samples (16-bit WAV or raw float array via API) are read as mono.
2. **Spectrogram** — audio is low-pass filtered (5 kHz), downsampled 4×, and transformed via a Hanning-windowed STFT (1024-sample windows, 50% overlap) using a radix-2 FFT.
3. **Peak extraction** — the strongest spectral peak is picked in each of 6 logarithmic frequency bands per frame, above the band-average magnitude.
4. **Fingerprinting** — each peak pair (anchor + target within a 5-peak zone) is hashed into a 32-bit address: `[anchor freq (9 bits)] [target freq (9 bits)] [delta time ms (14 bits)]`.
5. **Matching** — the sample's addresses are looked up in the store; for each song, matching (address, time) pairs are collected and scored by the largest cluster of consistent time offsets (100 ms bins). The song with the highest score wins.

## Project Layout

```
audio-sentinel/
├── cmd/sentinel/            # CLI entrypoint + HTTP/WebSocket server
├── internal/fingerprint/    # FFT, spectrogram, peaks, FindMatches, MatchWatchlist
├── internal/store/          # Store interface + SQLite implementation
├── internal/stream/         # WAV file reader → mono float64 PCM
├── internal/ingest/         # FFmpeg PCM ingestor for stream monitoring
├── internal/watcher/        # Per-stream watcher: ingest → fingerprint → match → detect
├── web/index.html           # Dashboard (REST + WebSocket)
├── Dockerfile               # Multi-stage build
├── docker-compose.yml       # Docker Compose with named volume
├── go.mod / go.sum
└── README.md
```

## Requirements

- Go 1.22+
- CGO enabled (for `mattn/go-sqlite3`)
- Docker + Compose (optional)

## Testing

```bash
go build ./...
go vet ./...
go test ./...
```

Manual smoke test:
```bash
rm -f /tmp/test.db
AUDIO_SENTINEL_DB=/tmp/test.db ./audio-sentinel add song.wav
AUDIO_SENTINEL_DB=/tmp/test.db ./audio-sentinel find clip.wav   # top match = song
AUDIO_SENTINEL_DB=/tmp/test.db ./audio-sentinel serve -addr :8080
```

## License

MIT
