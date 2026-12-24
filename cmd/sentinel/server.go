package main

import (
	"encoding/json"
	"log/slog"
	"net/http"
	"strconv"
	"sync"

	"audio-sentinel/internal/fingerprint"
	"audio-sentinel/internal/store"

	"github.com/gorilla/websocket"
)

var upgrader = websocket.Upgrader{
	ReadBufferSize:  1024,
	WriteBufferSize: 1024,
	CheckOrigin:     func(r *http.Request) bool { return true },
}

// Server is the HTTP + WebSocket API server.
type Server struct {
	db   store.Store
	addr string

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
	ID        uint64  `json:"id"`
	SongID    uint32  `json:"song_id"`
	Title     string  `json:"title"`
	Artist    string  `json:"artist"`
	Score     float64 `json:"score"`
	Source    string  `json:"source"`
	DetectedAt string `json:"detected_at"`
}

func newServer(db store.Store, addr string) *Server {
	return &Server{
		db:         db,
		addr:       addr,
		clients:    make(map[*client]bool),
		register:   make(chan *client),
		unregister: make(chan *client),
		broadcast:  make(chan detectionEvent, 256),
	}
}

func (s *Server) start() {
	go s.runHub()

	http.HandleFunc("/api/stats", s.handleStats)
	http.HandleFunc("/api/songs", s.handleSongs)
	http.HandleFunc("/api/watch", s.handleWatch)
	http.HandleFunc("/api/detections", s.handleDetections)
	http.HandleFunc("/api/detect", s.handleDetect)
	http.HandleFunc("/ws", s.handleWS)

	http.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		http.ServeFile(w, r, "web/index.html")
	})

	slog.Info("audio-sentinel listening", "addr", s.addr)
	if err := http.ListenAndServe(s.addr, nil); err != nil {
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

	// pump outgoing messages
	go func() {
		for ev := range c.send {
			if err := conn.WriteJSON(ev); err != nil {
				return
			}
		}
	}()

	// read loop (keep connection alive; ignore inbound)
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
	if r.Method != http.MethodGet {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	entries, err := s.db.ListWatchEntries()
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	writeJSON(w, entries)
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
