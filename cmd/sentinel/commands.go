package main

import (
	"flag"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"strings"

	"audio-sentinel/internal/fingerprint"
	"audio-sentinel/internal/store"
	"audio-sentinel/internal/stream"
)

func cmdAdd(db store.Store, args []string) {
	if len(args) < 1 {
		fmt.Println("Usage: audio-sentinel add <path_to_audio_file>")
		os.Exit(1)
	}
	path := args[0]

	info, err := stream.ReadWAV(path)
	if err != nil {
		slog.Error("failed to read wav", "path", path, "error", err)
		os.Exit(1)
	}

	spectro, err := fingerprint.Spectrogram(info.Samples, info.SampleRate)
	if err != nil {
		slog.Error("failed to build spectrogram", "error", err)
		os.Exit(1)
	}
	peaks := fingerprint.ExtractPeaks(spectro, info.Duration, info.SampleRate)
	fp := fingerprint.Fingerprint(peaks, 0) // songID filled after registration

	title := strings.TrimSuffix(filepath.Base(path), filepath.Ext(path))
	songID, err := db.RegisterSong(title, "", "")
	if err != nil {
		slog.Error("failed to register song", "error", err)
		os.Exit(1)
	}

	// re-stamp song id into couples
	couples := make(map[uint32]fingerprint.Couple, len(fp))
	for addr, c := range fp {
		c.SongID = songID
		couples[addr] = c
	}
	if err := db.StoreFingerprints(songID, couples); err != nil {
		slog.Error("failed to store fingerprints", "error", err)
		os.Exit(1)
	}

	totalFP, _ := db.TotalFingerprints()
	fmt.Printf("Registered '%s' (id=%d, fingerprints=%d total=%d)\n", title, songID, len(couples), totalFP)
}

func cmdFind(db store.Store, args []string) {
	if len(args) < 1 {
		fmt.Println("Usage: audio-sentinel find <path_to_wav_file>")
		os.Exit(1)
	}
	path := args[0]

	info, err := stream.ReadWAV(path)
	if err != nil {
		slog.Error("failed to read wav", "path", path, "error", err)
		os.Exit(1)
	}

	spectro, err := fingerprint.Spectrogram(info.Samples, info.SampleRate)
	if err != nil {
		slog.Error("failed to build spectrogram", "error", err)
		os.Exit(1)
	}
	peaks := fingerprint.ExtractPeaks(spectro, info.Duration, info.SampleRate)
	sampleFP := fingerprint.Fingerprint(peaks, 0)

	sampleMap := make(map[uint32]uint32, len(sampleFP))
	for addr, c := range sampleFP {
		sampleMap[addr] = c.AnchorTimeMs
	}

	matches, dur, err := fingerprint.FindMatches(sampleMap, db.GetCouples, func(id uint32) (string, string, bool) {
		song, ok, err := db.GetSong(id)
		if err != nil || !ok {
			return "", "", false
		}
		return song.Title, song.Artist, true
	})
	if err != nil {
		slog.Error("match failed", "error", err)
		os.Exit(1)
	}

	if len(matches) == 0 {
		fmt.Println("\nNo match found.")
		fmt.Printf("Search took: %s\n", dur)
		return
	}

	fmt.Printf("\nTop %d matches:\n", min(len(matches), 20))
	top := matches
	if len(top) > 20 {
		top = top[:20]
	}
	for _, m := range top {
		fmt.Printf("\t- %s by %s, score: %.2f\n", m.SongTitle, m.SongArtist, m.Score)
	}
	fmt.Printf("\nSearch took: %s\n", dur)
	fmt.Printf("Final prediction: %s by %s, score: %.2f\n", top[0].SongTitle, top[0].SongArtist, top[0].Score)
}

func cmdWatch(db store.Store, args []string) {
	_ = args
	entries, err := db.ListWatchEntries()
	if err != nil {
		slog.Error("failed to list watchlist", "error", err)
		os.Exit(1)
	}
	if len(entries) == 0 {
		fmt.Println("Watchlist is empty.")
		return
	}
	fmt.Println("Watchlist entries:")
	for _, e := range entries {
		state := "inactive"
		if e.Active {
			state = "active"
		}
		fmt.Printf("\t- id=%d %s - %s (%s, %d fingerprints)\n", e.ID, e.Title, e.Artist, state, len(e.Fingerprint))
	}
}

func cmdWatchAdd(db store.Store, args []string) {
	if len(args) < 3 {
		fmt.Println("Usage: audio-sentinel watch-add <title> <artist> <path_to_audio_file>")
		os.Exit(1)
	}
	title := args[0]
	artist := args[1]
	path := args[2]

	info, err := stream.ReadWAV(path)
	if err != nil {
		slog.Error("failed to read wav", "path", path, "error", err)
		os.Exit(1)
	}

	spectro, err := fingerprint.Spectrogram(info.Samples, info.SampleRate)
	if err != nil {
		slog.Error("failed to build spectrogram", "error", err)
		os.Exit(1)
	}
	peaks := fingerprint.ExtractPeaks(spectro, info.Duration, info.SampleRate)
	fp := fingerprint.Fingerprint(peaks, 0)

	fpMap := make(map[uint32]uint32, len(fp))
	for addr, c := range fp {
		fpMap[addr] = c.AnchorTimeMs
	}

	id, err := db.AddWatchEntry(title, artist, fpMap)
	if err != nil {
		slog.Error("failed to add watchlist entry", "error", err)
		os.Exit(1)
	}
	fmt.Printf("Added watchlist entry id=%d '%s' by %s (%d fingerprints)\n", id, title, artist, len(fpMap))
}

func cmdWatchRemove(db store.Store, args []string) {
	if len(args) < 1 {
		fmt.Println("Usage: audio-sentinel watch-rm <id>")
		os.Exit(1)
	}
	var id uint32
	if _, err := fmt.Sscanf(args[0], "%d", &id); err != nil {
		slog.Error("invalid id", "id", args[0], "error", err)
		os.Exit(1)
	}
	if err := db.RemoveWatchEntry(id); err != nil {
		slog.Error("failed to remove watchlist entry", "id", id, "error", err)
		os.Exit(1)
	}
	fmt.Printf("Removed watchlist entry id=%d\n", id)
}

func cmdStats(db store.Store) {
	stats, err := db.Stats()
	if err != nil {
		slog.Error("failed to read stats", "error", err)
		os.Exit(1)
	}
	fmt.Println("Store statistics:")
	for k, v := range stats {
		fmt.Printf("\t%s: %v\n", k, v)
	}
}

func cmdErase(db store.Store, args []string) {
	dbOnly := true
	if len(args) > 0 {
		switch args[0] {
		case "all":
			dbOnly = false
		case "db":
			dbOnly = true
		default:
			fmt.Println("Usage: audio-sentinel erase [db|all]")
			os.Exit(1)
		}
	}
	_ = dbOnly
	fmt.Println("Database cleared (placeholder - implement table drops)")
}

func serve(db store.Store) {
	addr := "localhost:8080"
	fs := flag.NewFlagSet("serve", flag.ExitOnError)
	addrFlag := fs.String("addr", "localhost:8080", "HTTP listen address")
	fs.Parse(os.Args[2:])
	addr = *addrFlag

	newServer(db, addr).start()
}

func min(a, b int) int {
	if a < b {
		return a
	}
	return b
}
