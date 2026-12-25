// Package watcher continuously ingests audio streams and matches them
// against registered watchlist fingerprints, emitting detection events.
package watcher

import (
	"context"
	"fmt"
	"log/slog"
	"sync"
	"time"

	"audio-sentinel/internal/fingerprint"
	"audio-sentinel/internal/ingest"
	"audio-sentinel/internal/store"
)

// OnDetection is called whenever a watchlist match is found.
type OnDetection func(entry fingerprint.WatchEntry, score float64, source string)

// Config holds watcher configuration.
type Config struct {
	SampleRate int        // PCM sample rate (e.g. 44100)
	Channels   int        // Audio channels (1 = mono)
	WindowSec  float64    // Analysis window length in seconds
	HopSec     float64    // Hop between windows in seconds
	Threshold  float64    // Minimum match score to report
}

// Stream is a watched audio source.
type Stream struct {
	ID   uint32
	URL  string
	Name string
}

// Watcher manages one goroutine per watched stream.
type Watcher struct {
	config   Config
	store    store.Store
	onDetect OnDetection

	mu     sync.Mutex
	streams map[uint32]*streamCtx
	nextID uint32
}

type streamCtx struct {
	url    string
	name   string
	cancel context.CancelFunc
	done   chan struct{}
}

// New creates a Watcher.
func New(cfg Config, s store.Store, onDetect OnDetection) *Watcher {
	return &Watcher{
		config:  cfg,
		store:   s,
		onDetect: onDetect,
		streams: make(map[uint32]*streamCtx),
	}
}

// AddStream starts watching a new audio source.
func (w *Watcher) AddStream(url, name string) uint32 {
	w.mu.Lock()
	defer w.mu.Unlock()

	w.nextID++
	id := w.nextID

	ctx, cancel := context.WithCancel(context.Background())
	sc := &streamCtx{url: url, name: name, cancel: cancel, done: make(chan struct{})}
	w.streams[id] = sc

	go w.watchLoop(ctx, id, url, name)

	slog.Info("stream watcher started", "id", id, "name", name, "url", url)
	return id
}

// RemoveStream stops watching a stream by ID.
func (w *Watcher) RemoveStream(id uint32) error {
	w.mu.Lock()
	sc, ok := w.streams[id]
	if !ok {
		w.mu.Unlock()
		return fmt.Errorf("stream %d not found", id)
	}
	w.mu.Unlock()

	sc.cancel()
	<-sc.done
	slog.Info("stream watcher stopped", "id", id, "name", sc.name)
	return nil
}// List returns all currently watched streams.
func (w *Watcher) List() []Stream {
	w.mu.Lock()
	defer w.mu.Unlock()

	out := make([]Stream, 0, len(w.streams))
	for id, sc := range w.streams {
		out = append(out, Stream{ID: id, URL: sc.url, Name: sc.name})
	}
	return out
}

// Stop stops all stream watchers.
func (w *Watcher) Stop() {
	w.mu.Lock()
	ids := make([]uint32, 0, len(w.streams))
	for id := range w.streams {
		ids = append(ids, id)
	}
	w.mu.Unlock()

	for _, id := range ids {
		_ = w.RemoveStream(id)
	}
}

func (w *Watcher) watchLoop(ctx context.Context, id uint32, url, name string) {
	defer func() {
		w.mu.Lock()
		sc, ok := w.streams[id]
		delete(w.streams, id)
		w.mu.Unlock()
		if ok {
			close(sc.done)
		}
	}()

	player := ingest.New(url, w.config.SampleRate, w.config.Channels)
	if err := player.Start(); err != nil {
		slog.Error("failed to start ingestor", "id", id, "url", url, "error", err)
		return
	}
	defer player.Close()

	// Window size in samples
	windowSamples := int(float64(w.config.SampleRate) * w.config.WindowSec)
	hopSamples := int(float64(w.config.SampleRate) * w.config.HopSec)
	if hopSamples <= 0 {
		hopSamples = windowSamples / 2
	}

	buf := make([]float64, 0, windowSamples*2)
	scratch := make([]float64, windowSamples)

	for {
		select {
		case <-ctx.Done():
			return
		default:
		}

		n, err := player.Read(scratch)
		if n > 0 {
			buf = append(buf, scratch[:n]...)
		}
		if err != nil {
			if err == context.Canceled {
				return
			}
			// Non-fatal read errors (e.g. brief ffmpeg hiccup) - continue
			slog.Warn("ingest read error", "id", id, "error", err)
			time.Sleep(100 * time.Millisecond)
			continue
		}

		// Process complete windows
		for len(buf) >= windowSamples {
			window := buf[:windowSamples]
			buf = buf[hopSamples:]

			if matched := w.processWindow(window, name); matched {
				// Cooldown: skip ahead slightly to avoid duplicate detections
				skip := hopSamples / 2
				if len(buf) > skip {
					buf = buf[skip:]
				}
			}
		}
	}
}

func (w *Watcher) processWindow(samples []float64, source string) bool {
	dur := float64(len(samples)) / float64(w.config.SampleRate)

	spectro, err := fingerprint.Spectrogram(samples, w.config.SampleRate)
	if err != nil {
		slog.Warn("spectrogram failed", "source", source, "error", err)
		return false
	}

	peaks := fingerprint.ExtractPeaks(spectro, dur, w.config.SampleRate)
	sampleFP := fingerprint.Fingerprint(peaks, 0)
	sampleMap := make(map[uint32]uint32, len(sampleFP))
	for addr, c := range sampleFP {
		sampleMap[addr] = c.AnchorTimeMs
	}

	// Load active watchlist entries
	entries, err := w.store.ListWatchEntries()
	if err != nil {
		slog.Error("failed to list watchlist", "error", err)
		return false
	}

	var wlEntries []fingerprint.WatchEntry
	for _, e := range entries {
		if !e.Active {
			continue
		}
		wlEntries = append(wlEntries, fingerprint.WatchEntry{
			ID:          e.ID,
			Title:       e.Title,
			Artist:      e.Artist,
			Fingerprint: e.Fingerprint,
			Active:      e.Active,
		})
	}

	if len(wlEntries) == 0 {
		return false
	}

	matches, _, err := fingerprint.MatchWatchlist(sampleMap, wlEntries, w.config.Threshold)
	if err != nil {
		slog.Error("watchlist match failed", "source", source, "error", err)
		return false
	}

	if len(matches) == 0 {
		return false
	}

	top := matches[0]
	slog.Info("watchlist match detected", "source", source, "title", top.SongTitle, "artist", top.SongArtist, "score", top.Score)

	if w.onDetect != nil {
		w.onDetect(fingerprint.WatchEntry{
			ID:          top.SongID,
			Title:       top.SongTitle,
			Artist:      top.SongArtist,
			Fingerprint: nil,
			Active:      true,
		}, top.Score, source)
	}

	return true
}
