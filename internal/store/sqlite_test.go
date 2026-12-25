package store

import (
	"path/filepath"
	"testing"

	"audio-sentinel/internal/fingerprint"
)

func newTestStore(t *testing.T) *SQLiteStore {
	t.Helper()
	dir := t.TempDir()
	path := filepath.Join(dir, "test.db")
	store, err := NewSQLiteStore(path)
	if err != nil {
		t.Fatalf("failed to create test store: %v", err)
	}
	return store
}

func TestStore_SongRegisterAndList(t *testing.T) {
	db := newTestStore(t)

	id, err := db.RegisterSong("Song One", "Artist One", "yt1")
	if err != nil {
		t.Fatalf("RegisterSong: %v", err)
	}

	songs, err := db.ListSongs()
	if err != nil {
		t.Fatalf("ListSongs: %v", err)
	}
	if len(songs) != 1 || songs[0].Title != "Song One" || songs[0].ID != id {
		t.Errorf("unexpected songs: %+v", songs)
	}

	song, ok, err := db.GetSong(id)
	if err != nil || !ok {
		t.Fatalf("GetSong: ok=%v err=%v", ok, err)
	}
	if song.Title != "Song One" || song.Artist != "Artist One" {
		t.Errorf("unexpected song: %+v", song)
	}
}

func TestStore_DeleteSong(t *testing.T) {
	db := newTestStore(t)

	id, err := db.RegisterSong("To Delete", "Artist", "yt2")
	if err != nil {
		t.Fatalf("RegisterSong: %v", err)
	}

	if err := db.DeleteSong(id); err != nil {
		t.Fatalf("DeleteSong: %v", err)
	}

	songs, err := db.ListSongs()
	if err != nil {
		t.Fatalf("ListSongs: %v", err)
	}
	if len(songs) != 0 {
		t.Errorf("expected no songs after delete, got %d", len(songs))
	}
}

func TestStore_Fingerprints(t *testing.T) {
	db := newTestStore(t)

	songID, err := db.RegisterSong("FP Song", "FP Artist", "yt3")
	if err != nil {
		t.Fatalf("RegisterSong: %v", err)
	}

	couples := map[uint32]fingerprint.Couple{
		100: {AnchorTimeMs: 1000, SongID: songID},
		200: {AnchorTimeMs: 2000, SongID: songID},
	}
	if err := db.StoreFingerprints(songID, couples); err != nil {
		t.Fatalf("StoreFingerprints: %v", err)
	}

	couplesByAddr, err := db.GetCouples([]uint32{100, 200, 999})
	if err != nil {
		t.Fatalf("GetCouples: %v", err)
	}
	if len(couplesByAddr[100]) != 1 || couplesByAddr[100][0].AnchorTimeMs != 1000 {
		t.Errorf("unexpected couples for address 100: %+v", couplesByAddr[100])
	}
	if len(couplesByAddr[999]) != 0 {
		t.Errorf("expected no couples for address 999, got %+v", couplesByAddr[999])
	}

	total, err := db.TotalFingerprints()
	if err != nil {
		t.Fatalf("TotalFingerprints: %v", err)
	}
	if total != 2 {
		t.Errorf("expected 2 total fingerprints, got %d", total)
	}
}

func TestStore_Watchlist(t *testing.T) {
	db := newTestStore(t)

	id, err := db.AddWatchEntry("Watch Song", "Watch Artist", map[uint32]uint32{100: 500})
	if err != nil {
		t.Fatalf("AddWatchEntry: %v", err)
	}

	entries, err := db.ListWatchEntries()
	if err != nil {
		t.Fatalf("ListWatchEntries: %v", err)
	}
	if len(entries) != 1 || entries[0].ID != id || entries[0].Title != "Watch Song" {
		t.Errorf("unexpected watchlist entries: %+v", entries)
	}
	if !entries[0].Active {
		t.Error("expected active entry")
	}

	if err := db.RemoveWatchEntry(id); err != nil {
		t.Fatalf("RemoveWatchEntry: %v", err)
	}

	entries, err = db.ListWatchEntries()
	if err != nil {
		t.Fatalf("ListWatchEntries: %v", err)
	}
	if len(entries) != 0 {
		t.Errorf("expected empty watchlist after remove, got %d", len(entries))
	}
}

func TestStore_Detections(t *testing.T) {
	db := newTestStore(t)

	songID, err := db.RegisterSong("Detect Song", "Detect Artist", "yt4")
	if err != nil {
		t.Fatalf("RegisterSong: %v", err)
	}

	id, err := db.RecordDetection(songID, "Detect Song", "Detect Artist", 5.0, "stream-1")
	if err != nil {
		t.Fatalf("RecordDetection: %v", err)
	}

	dets, err := db.ListDetections(50)
	if err != nil {
		t.Fatalf("ListDetections: %v", err)
	}
	if len(dets) != 1 || dets[0].ID != id || dets[0].Score != 5.0 {
		t.Errorf("unexpected detections: %+v", dets)
	}

	total, err := db.TotalDetections()
	if err != nil {
		t.Fatalf("TotalDetections: %v", err)
	}
	if total != 1 {
		t.Errorf("expected 1 total detection, got %d", total)
	}
}

func TestStore_Stats(t *testing.T) {
	db := newTestStore(t)

	_, err := db.RegisterSong("Stats Song", "Stats Artist", "yt5")
	if err != nil {
		t.Fatalf("RegisterSong: %v", err)
	}

	stats, err := db.Stats()
	if err != nil {
		t.Fatalf("Stats: %v", err)
	}
	if stats["songs"] != 1 {
		t.Errorf("expected stats songs=1, got %v", stats["songs"])
	}
}