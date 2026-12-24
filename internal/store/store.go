package store

import (
	"audio-sentinel/internal/fingerprint"
	"time"
)

// Song is a registered audio reference.
type Song struct {
	ID        uint32
	Title     string
	Artist    string
	YouTubeID string
	Key       string
}

// Detection records a live match event.
type Detection struct {
	ID        uint64
	SongID    uint32
	SongTitle string
	SongArtist string
	Score     float64
	DetectedAt time.Time
	Source    string
}

// WatchEntry is an audio signature the system watches for in live streams.
type WatchEntry struct {
	ID        uint32
	Title     string
	Artist    string
	Fingerprint map[uint32]uint32 // address -> anchor time ms
	Active    bool
}

// Store is the persistence abstraction.
type Store interface {
	Close() error

	// Songs
	RegisterSong(title, artist, ytID string) (uint32, error)
	GetSong(id uint32) (Song, bool, error)
	GetSongByKey(key string) (Song, bool, error)
	ListSongs() ([]Song, error)
	DeleteSong(id uint32) error

	// Fingerprints
	StoreFingerprints(songID uint32, fingerprints map[uint32]fingerprint.Couple) error
	GetCouples(addresses []uint32) (map[uint32][]fingerprint.Couple, error)
	TotalFingerprints() (int, error)

	// Watchlist
	AddWatchEntry(title, artist string, fp map[uint32]uint32) (uint32, error)
	ListWatchEntries() ([]WatchEntry, error)
	RemoveWatchEntry(id uint32) error

	// Detections
	RecordDetection(songID uint32, title, artist string, score float64, source string) (uint64, error)
	ListDetections(limit int) ([]Detection, error)
	TotalDetections() (int, error)

	Stats() (map[string]interface{}, error)
}
