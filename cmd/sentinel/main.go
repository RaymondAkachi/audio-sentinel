package main

import (
	"fmt"
	"log/slog"
	"os"

	"audio-sentinel/internal/store"
)

const defaultDSN = "data/db.sqlite3"

func main() {
	if len(os.Args) < 2 {
		printUsage()
		os.Exit(1)
	}

	dsn := os.Getenv("AUDIO_SENTINEL_DB")
	if dsn == "" {
		dsn = defaultDSN
	}

	db, err := store.NewSQLiteStore(dsn)
	if err != nil {
		slog.Error("failed to open store", "error", err)
		os.Exit(1)
	}
	defer db.Close()

	switch os.Args[1] {
	case "serve":
		serve(db)
	case "add":
		cmdAdd(db, os.Args[2:])
	case "find":
		cmdFind(db, os.Args[2:])
	case "watch":
		cmdWatch(db, os.Args[2:])
	case "watch-add":
		cmdWatchAdd(db, os.Args[2:])
	case "watch-rm":
		cmdWatchRemove(db, os.Args[2:])
	case "stats":
		cmdStats(db)
	case "erase":
		cmdErase(db, os.Args[2:])
	default:
		printUsage()
		os.Exit(1)
	}
}

func printUsage() {
	fmt.Println("audio-sentinel - real-time audio fingerprinting & stream monitoring")
	fmt.Println()
	fmt.Println("Usage: audio-sentinel <command> [args]")
	fmt.Println()
	fmt.Println("Commands:")
	fmt.Println("  serve [-addr <host:port>]   Start HTTP + WebSocket server")
	fmt.Println("  add <path>                  Fingerprint and register an audio file")
	fmt.Println("  find <path>                 Fingerprint a file and match against store")
	fmt.Println("  watch                       List active watchlist entries")
	fmt.Println("  watch-add <title> <artist> <path>   Add a watchlist entry from a WAV file")
	fmt.Println("  watch-rm <id>               Remove a watchlist entry by id")
	fmt.Println("  stats                       Show store statistics")
	fmt.Println("  erase [db|all]              Clear store (db only by default)")
}
