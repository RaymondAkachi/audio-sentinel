package main

import (
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"strconv"
	"strings"
	"sync"

	"audio-sentinel/internal/fingerprint"
	"audio-sentinel/internal/store"
	"audio-sentinel/internal/watcher"

	"github.com/gorilla/websocket"
)

var upgrader = websocket.Upgrader{
	ReadBufferSize:  1024,
	WriteBufferSize: 1024,
	CheckOrigin:     func(r *http.Request) bool { return true },
}

// Server is the HTTP + WebSocket API server.
type Server struct {
	db     store.Store
	addr   string
	watcher *watcher.Watcher

	mu      sync.Mutex
	clients map[*client]bool
	register chan *client
	unregister chan *client
	broadcast chan detectionEvent
}

type client struct {
	conn *websocket.Conn
	send chan detectionEvent
}

type detectionEvent struct {
	Type string      `json:"type"`
	Data interface{} `json:"data"`
}

type detectionPayload struct {
	ID         uint64  `json:"id"`
	SongID     uint32  `json:"song_id"`
	Title      string  `json:"title"`
	Artist     string  `json:"artist"`
	Score      float64 `json:"score"`
	Source     string  `json:"source"`
	DetectedAt string  `json:"detected_at"`
}

type streamRequest struct {
	URL  string `json:"url"`
	Name string `json:"name"`
}

func newServer(db store.Store, addr string) *Server {
	s := &Server{
		db:         db,
		addr:       addr,
		clients:    make(map[*client]bool),
		register:   make(chan *client),
		unregister: make(chan *client),
		broadcast:  make(chan detectionEvent, 256),
	}
	s.watcher = watcher.New(watcher.Config{
		SampleRate: 44100,
		Channels:   1,
		WindowSec:  3.0,
		HopSec:     1.5,
		Threshold:  2.0,
	}, db, s.onDetection)
	return s
}

func (s *Server) onDetection(entry fingerprint.WatchEntry, score float64, source string) {
	id, err := s.db.RecordDetection(entry.ID, entry.Title, entry.Artist, score, source)
	if err != nil {
		slog.Error("record detection failed", "error", err)
		return
	}
	s.notify(detectionEvent{
		Type: "detection",
		Data: detectionPayload{
			ID:         id,
			SongID:     entry.ID,
			Title:      entry.Title,
			Artist:     entry.Artist,
			Score:      score,
			Source:     source,
			DetectedAt: "now",
		},
	})
}

func (s *Server) start() {
	mux := http.NewServeMux()

	mux.HandleFunc("/api/stats", s.handleStats)
	mux.HandleFunc("/api/songs", s.handleSongs)
	mux.HandleFunc("/api/watch", s.handleWatch)
	mux.HandleFunc("/api/watch/", s.handleWatch)
	mux.HandleFunc("/api/detections", s.handleDetections)
	mux.HandleFunc("/api/streams", s.handleStreams)
	mux.HandleFunc("/api/streams/", s.handleStreams)
	mux.HandleFunc("/api/detect", s.handleDetect)
	mux.HandleFunc("/ws", s.handleWS)
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		http.ServeFile(w, r, "web/index.html")
	})

	go s.runHub()

	slog.Info("audio-sentinel listening", "addr", s.addr)
	if err := http.ListenAndServe(s.addr, mux); err != nil {
		slog.Error("server error", "error", err)
	}
}

func (s *Server) runHub() {
	for {
		select {
		case c := <-s.register:
			s.mu.Lock()
			s.clients[c] = true
			s.mu.Unlock()
		case c := <-s.unregister:
			s.mu.Lock()
			if _, ok := s.clients[c]; ok {
				delete(s.clients, c)
				close(c.send)
			}
			s.mu.Unlock()
		case event := <-s.broadcast:
			s.mu.Lock()
			for c := range s.clients {
				select {
				case c.send <- event:
				default:
					close(c.send)
					delete(s.clients, c)
				}
			}
			s.mu.Unlock()
		}
	}
}

func (s *Server) notify(ev detectionEvent) {
	select {
	case s.broadcast <- ev:
	default:
		slog.Warn("broadcast channel full, dropping event")
	}
}

func (s *Server) handleWS(w http.ResponseWriter, r *http.Request) {
	conn, err := upgrader.Upgrade(w, r, nil)
	if err != nil {
		slog.Error("websocket upgrade failed", "error", err)
		return
	}
	c := &client{conn: conn, send: make(chan detectionEvent, 64)}
	s.register <- c

	defer func() {
		s.unregister <- c
		conn.Close()
	}()

	go func() {
		for ev := range c.send {
			if err := conn.WriteJSON(ev); err != nil {
				return
			}
		}
	}()

	for {
		if _, _, err := conn.NextReader(); err != nil {
			return
		}
	}
}

func (s *Server) handleStats(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	stats, err := s.db.Stats()
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	writeJSON(w, stats)
}

func (s *Server) handleSongs(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	songs, err := s.db.ListSongs()
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	writeJSON(w, songs)
}

func (s *Server) handleWatch(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodGet:
		entries, err := s.db.ListWatchEntries()
		if err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		writeJSON(w, entries)
		return
	case http.MethodPost:
		var req struct {
			Title      string   `json:"title"`
			Artist     string   `json:"artist"`
			Samples    []float64 `json:"samples"`
			SampleRate int      `json:"sample_rate"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		if req.Title == "" {
			http.Error(w, "title required", http.StatusBadRequest)
			return
		}
		if len(req.Samples) == 0 {
			http.Error(w, "samples required", http.StatusBadRequest)
			return
		}
		rate := req.SampleRate
		if rate == 0 {
			rate = 44100
		}

		spectro, err := fingerprint.Spectrogram(req.Samples, rate)
		if err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		peaks := fingerprint.ExtractPeaks(spectro, float64(len(req.Samples))/float64(rate), rate)
		fp := fingerprint.Fingerprint(peaks, 0)

		fpMap := make(map[uint32]uint32, len(fp))
		for addr, c := range fp {
			fpMap[addr] = c.AnchorTimeMs
		}

		id, err := s.db.AddWatchEntry(req.Title, req.Artist, fpMap)
		if err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		writeJSON(w, map[string]interface{}{"id": id, "title": req.Title, "artist": req.Artist, "fingerprints": len(fpMap)})
		return
	case http.MethodDelete:
		parts := strings.Split(strings.Trim(r.URL.Path, "/"), "/")
		if len(parts) != 3 || parts[0] != "api" || parts[1] != "watch" {
			http.Error(w, "invalid path", http.StatusBadRequest)
			return
		}
		var id uint32
		if _, err := fmt.Sscanf(parts[2], "%d", &id); err != nil {
			http.Error(w, "invalid watch id", http.StatusBadRequest)
			return
		}
		if err := s.db.RemoveWatchEntry(id); err != nil {
			http.Error(w, err.Error(), http.StatusNotFound)
			return
		}
		w.WriteHeader(http.StatusNoContent)
		return
	default:
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
	}
}

func (s *Server) handleDetections(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	limit := 50
	if v := r.URL.Query().Get("limit"); v != "" {
		if n, err := strconv.Atoi(v); err == nil && n > 0 {
			limit = n
		}
	}
	dets, err := s.db.ListDetections(limit)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	payload := make([]detectionPayload, 0, len(dets))
	for _, d := range dets {
		payload = append(payload, detectionPayload{
			ID:         d.ID,
			SongID:     d.SongID,
			Title:      d.SongTitle,
			Artist:     d.SongArtist,
			Score:      d.Score,
			Source:     d.Source,
			DetectedAt: d.DetectedAt.UTC().Format("15:04:05"),
		})
	}
	writeJSON(w, payload)
}

func (s *Server) handleStreams(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodGet:
		streams := s.watcher.List()
		writeJSON(w, streams)
		return
	case http.MethodPost:
		var req streamRequest
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		if req.URL == "" {
			http.Error(w, "url required", http.StatusBadRequest)
			return
		}
		name := req.Name
		if name == "" {
			name = req.URL
		}
		id := s.watcher.AddStream(req.URL, name)
		writeJSON(w, map[string]interface{}{"id": id, "url": req.URL, "name": name})
		return
	case http.MethodDelete:
		parts := strings.Split(strings.Trim(r.URL.Path, "/"), "/")
		if len(parts) != 3 || parts[0] != "api" || parts[1] != "streams" {
			http.Error(w, "invalid path", http.StatusBadRequest)
			return
		}
		id, err := strconv.ParseUint(parts[2], 10, 32)
		if err != nil {
			http.Error(w, "invalid stream id", http.StatusBadRequest)
			return
		}
		if err := s.watcher.RemoveStream(uint32(id)); err != nil {
			http.Error(w, err.Error(), http.StatusNotFound)
			return
		}
		w.WriteHeader(http.StatusNoContent)
		return
	default:
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
	}
}

type detectRequest struct {
	Samples   []float64 `json:"samples"`
	SampleRate int      `json:"sample_rate"`
	Source    string   `json:"source"`
}

func (s *Server) handleDetect(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	var req detectRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	if len(req.Samples) == 0 {
		http.Error(w, "samples required", http.StatusBadRequest)
		return
	}
	rate := req.SampleRate
	if rate == 0 {
		rate = 44100
	}
	source := req.Source
	if source == "" {
		source = "api"
	}

	spectro, err := fingerprint.Spectrogram(req.Samples, rate)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	peaks := fingerprint.ExtractPeaks(spectro, float64(len(req.Samples))/float64(rate), rate)
	sampleFP := fingerprint.Fingerprint(peaks, 0)
	sampleMap := make(map[uint32]uint32, len(sampleFP))
	for addr, c := range sampleFP {
		sampleMap[addr] = c.AnchorTimeMs
	}

	matches, _, err := fingerprint.FindMatches(sampleMap, s.db.GetCouples, func(id uint32) (string, string, bool) {
		song, ok, err := s.db.GetSong(id)
		if err != nil || !ok {
			return "", "", false
		}
		return song.Title, song.Artist, true
	})
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}

	if len(matches) > 0 {
		top := matches[0]
		id, err := s.db.RecordDetection(top.SongID, top.SongTitle, top.SongArtist, top.Score, source)
		if err != nil {
			slog.Error("record detection failed", "error", err)
		} else {
			s.notify(detectionEvent{
				Type: "detection",
				Data: detectionPayload{
					ID:         id,
					SongID:     top.SongID,
					Title:      top.SongTitle,
					Artist:     top.SongArtist,
					Score:      top.Score,
					Source:     source,
					DetectedAt: "now",
				},
			})
		}
	}

	writeJSON(w, map[string]interface{}{
		"matches": matches,
		"count":   len(matches),
	})
}

func writeJSON(w http.ResponseWriter, v interface{}) {
	w.Header().Set("Content-Type", "application/json")
	if err := json.NewEncoder(w).Encode(v); err != nil {
		slog.Error("write json failed", "error", err)
	}
}
