package store

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"audio-sentinel/internal/fingerprint"

	_ "github.com/mattn/go-sqlite3"
)

type SQLiteStore struct {
	db *sql.DB
}

func NewSQLiteStore(dataSourceName string) (*SQLiteStore, error) {
	if !strings.Contains(dataSourceName, "?_busy_timeout") {
		if strings.Contains(dataSourceName, "?") {
			dataSourceName += "&_busy_timeout=5000"
		} else {
			dataSourceName += "?_busy_timeout=5000"
		}
	}
	db, err := sql.Open("sqlite3", dataSourceName)
	if err != nil {
		return nil, fmt.Errorf("open sqlite: %w", err)
	}
	if err := createTables(db); err != nil {
		db.Close()
		return nil, fmt.Errorf("create tables: %w", err)
	}
	return &SQLiteStore{db: db}, nil
}

func createTables(db *sql.DB) error {
	stmts := []string{
		`CREATE TABLE IF NOT EXISTS songs (
			id INTEGER PRIMARY KEY,
			title TEXT NOT NULL,
			artist TEXT NOT NULL,
			ytID TEXT,
			key TEXT NOT NULL UNIQUE
		);`,
		`CREATE TABLE IF NOT EXISTS fingerprints (
			address INTEGER NOT NULL,
			anchorTimeMs INTEGER NOT NULL,
			songID INTEGER NOT NULL,
			PRIMARY KEY (address, anchorTimeMs, songID)
		);`,
		`CREATE INDEX IF NOT EXISTS idx_fingerprints_address ON fingerprints(address);`,
		`CREATE INDEX IF NOT EXISTS idx_fingerprints_song ON fingerprints(songID);`,
		`CREATE TABLE IF NOT EXISTS watchlist (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			title TEXT NOT NULL,
			artist TEXT NOT NULL,
			fingerprint TEXT NOT NULL,
			active INTEGER NOT NULL DEFAULT 1
		);`,
		`CREATE TABLE IF NOT EXISTS detections (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			songID INTEGER NOT NULL,
			title TEXT NOT NULL,
			artist TEXT NOT NULL,
			score REAL NOT NULL,
			source TEXT NOT NULL,
			detected_at TEXT NOT NULL
		);`,
		`CREATE INDEX IF NOT EXISTS idx_detections_song ON detections(songID);`,
		`CREATE INDEX IF NOT EXISTS idx_detections_at ON detections(detected_at);`,
	}
	for _, s := range stmts {
		if _, err := db.Exec(s); err != nil {
			return fmt.Errorf("exec %q: %w", s[:60], err)
		}
	}
	return nil
}

func (s *SQLiteStore) Close() error {
	if s.db != nil {
		return s.db.Close()
	}
	return nil
}

func (s *SQLiteStore) RegisterSong(title, artist, ytID string) (uint32, error) {
	tx, err := s.db.Begin()
	if err != nil {
		return 0, err
	}
	defer tx.Rollback()

	songID := uint32(hashString(title + "||" + artist))
	key := title + "---" + artist

	res, err := tx.Exec(`INSERT INTO songs (id, title, artist, ytID, key) VALUES (?, ?, ?, ?, ?)`,
		songID, title, artist, ytID, key)
	if err != nil {
		return 0, fmt.Errorf("insert song: %w", err)
	}
	id, _ := res.LastInsertId()
	if id != 0 {
		songID = uint32(id)
	}
	if err := tx.Commit(); err != nil {
		return 0, err
	}
	return songID, nil
}

func (s *SQLiteStore) GetSong(id uint32) (Song, bool, error) {
	row := s.db.QueryRow(`SELECT id, title, artist, ytID, key FROM songs WHERE id = ?`, id)
	var song Song
	if err := row.Scan(&song.ID, &song.Title, &song.Artist, &song.YouTubeID, &song.Key); err != nil {
		if err == sql.ErrNoRows {
			return Song{}, false, nil
		}
		return Song{}, false, err
	}
	return song, true, nil
}

func (s *SQLiteStore) GetSongByKey(key string) (Song, bool, error) {
	row := s.db.QueryRow(`SELECT id, title, artist, ytID, key FROM songs WHERE key = ?`, key)
	var song Song
	if err := row.Scan(&song.ID, &song.Title, &song.Artist, &song.YouTubeID, &song.Key); err != nil {
		if err == sql.ErrNoRows {
			return Song{}, false, nil
		}
		return Song{}, false, err
	}
	return song, true, nil
}

func (s *SQLiteStore) ListSongs() ([]Song, error) {
	rows, err := s.db.Query(`SELECT id, title, artist, ytID, key FROM songs ORDER BY id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]Song, 0)
	for rows.Next() {
		var s Song
		if err := rows.Scan(&s.ID, &s.Title, &s.Artist, &s.YouTubeID, &s.Key); err != nil {
			return nil, err
		}
		out = append(out, s)
	}
	return out, rows.Err()
}

func (s *SQLiteStore) DeleteSong(id uint32) error {
	_, err := s.db.Exec(`DELETE FROM songs WHERE id = ?`, id)
	return err
}

func (s *SQLiteStore) StoreFingerprints(songID uint32, fingerprints map[uint32]fingerprint.Couple) error {
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()

	stmt, err := tx.Prepare(`INSERT OR REPLACE INTO fingerprints (address, anchorTimeMs, songID) VALUES (?, ?, ?)`)
	if err != nil {
		return err
	}
	defer stmt.Close()

	for address, c := range fingerprints {
		if _, err := stmt.Exec(address, c.AnchorTimeMs, c.SongID); err != nil {
			return err
		}
	}
	return tx.Commit()
}

func (s *SQLiteStore) GetCouples(addresses []uint32) (map[uint32][]fingerprint.Couple, error) {
	out := make(map[uint32][]fingerprint.Couple)
	for _, address := range addresses {
		rows, err := s.db.Query(`SELECT anchorTimeMs, songID FROM fingerprints WHERE address = ?`, address)
		if err != nil {
			return nil, err
		}
		for rows.Next() {
			var c fingerprint.Couple
			if err := rows.Scan(&c.AnchorTimeMs, &c.SongID); err != nil {
				rows.Close()
				return nil, err
			}
			out[address] = append(out[address], c)
		}
		rows.Close()
	}
	return out, nil
}

func (s *SQLiteStore) TotalFingerprints() (int, error) {
	var n int
	err := s.db.QueryRow(`SELECT COUNT(*) FROM fingerprints`).Scan(&n)
	return n, err
}

func (s *SQLiteStore) AddWatchEntry(title, artist string, fp map[uint32]uint32) (uint32, error) {
	b, err := json.Marshal(fp)
	if err != nil {
		return 0, err
	}
	res, err := s.db.Exec(`INSERT INTO watchlist (title, artist, fingerprint, active) VALUES (?, ?, ?, 1)`,
		title, artist, string(b))
	if err != nil {
		return 0, err
	}
	id, _ := res.LastInsertId()
	return uint32(id), nil
}

func (s *SQLiteStore) ListWatchEntries() ([]WatchEntry, error) {
	rows, err := s.db.Query(`SELECT id, title, artist, fingerprint, active FROM watchlist ORDER BY id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]WatchEntry, 0)
	for rows.Next() {
		var w WatchEntry
		var active int
		var fpStr string
		if err := rows.Scan(&w.ID, &w.Title, &w.Artist, &fpStr, &active); err != nil {
			return nil, err
		}
		w.Active = active == 1
		if err := json.Unmarshal([]byte(fpStr), &w.Fingerprint); err != nil {
			w.Fingerprint = nil
		}
		out = append(out, w)
	}
	return out, rows.Err()
}

func (s *SQLiteStore) RemoveWatchEntry(id uint32) error {
	_, err := s.db.Exec(`DELETE FROM watchlist WHERE id = ?`, id)
	return err
}

func (s *SQLiteStore) RecordDetection(songID uint32, title, artist string, score float64, source string) (uint64, error) {
	res, err := s.db.Exec(`INSERT INTO detections (songID, title, artist, score, source, detected_at) VALUES (?, ?, ?, ?, ?, ?)`,
		songID, title, artist, score, source, time.Now().UTC().Format(time.RFC3339))
	if err != nil {
		return 0, err
	}
	id, _ := res.LastInsertId()
	return uint64(id), nil
}

func (s *SQLiteStore) ListDetections(limit int) ([]Detection, error) {
	rows, err := s.db.Query(`SELECT id, songID, title, artist, score, source, detected_at FROM detections ORDER BY id DESC LIMIT ?`, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Detection
	for rows.Next() {
		var d Detection
		var at string
		if err := rows.Scan(&d.ID, &d.SongID, &d.SongTitle, &d.SongArtist, &d.Score, &d.Source, &at); err != nil {
			return nil, err
		}
		if t, err := time.Parse(time.RFC3339, at); err == nil {
			d.DetectedAt = t
		}
		out = append(out, d)
	}
	return out, rows.Err()
}

func (s *SQLiteStore) TotalDetections() (int, error) {
	var n int
	err := s.db.QueryRow(`SELECT COUNT(*) FROM detections`).Scan(&n)
	return n, err
}

func (s *SQLiteStore) Stats() (map[string]interface{}, error) {
	stats := map[string]interface{}{}
	var songs, fps, det int
	s.db.QueryRow(`SELECT COUNT(*) FROM songs`).Scan(&songs)
	s.db.QueryRow(`SELECT COUNT(*) FROM fingerprints`).Scan(&fps)
	s.db.QueryRow(`SELECT COUNT(*) FROM detections`).Scan(&det)
	stats["songs"] = songs
	stats["fingerprints"] = fps
	stats["detections"] = det
	return stats, nil
}

func hashString(s string) uint32 {
	var h uint32 = 5381
	for i := 0; i < len(s); i++ {
		h = ((h << 5) + h) + uint32(s[i])
	}
	return h
}
