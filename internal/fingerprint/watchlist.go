package fingerprint

import "time"

// WatchEntry is an in-memory watchlist signature the watcher matches against.
type WatchEntry struct {
	ID          uint32
	Title       string
	Artist      string
	Fingerprint map[uint32]uint32 // address -> anchor time ms
	Active      bool
}

// MatchWatchlist scores a sample fingerprint against a list of watchlist
// entries and returns the best matches above threshold.
func MatchWatchlist(sampleFingerprint map[uint32]uint32, entries []WatchEntry, threshold float64) ([]Match, time.Duration, error) {
	start := time.Now()

	addresses := make([]uint32, 0, len(sampleFingerprint))
	for address := range sampleFingerprint {
		addresses = append(addresses, address)
	}

	type entryMatch struct {
		entry   WatchEntry
		score   float64
		timestamp uint32
	}

	var results []entryMatch

	for _, entry := range entries {
		if !entry.Active || len(entry.Fingerprint) == 0 {
			continue
		}

		// songID -> [(sampleTimeMs, dbTimeMs)] where dbTimeMs is the entry's anchor time
		matches := make(map[uint32][]timePair)
		earliest := make(map[uint32]uint32)

		for _, address := range addresses {
			sampleTime := sampleFingerprint[address]
			if anchorTime, ok := entry.Fingerprint[address]; ok {
				key := entry.ID
				matches[key] = append(matches[key], timePair{sampleTime, anchorTime})
				if existing, ok := earliest[key]; !ok || anchorTime < existing {
					earliest[key] = anchorTime
				}
			}
		}

		scores := analyzeRelativeTiming(matches)
		for _, score := range scores {
			if score >= threshold {
				results = append(results, entryMatch{
					entry:     entry,
					score:     score,
					timestamp: earliest[entry.ID],
				})
				break
			}
		}
	}

	// Sort by score descending
	for i := 0; i < len(results); i++ {
		for j := i + 1; j < len(results); j++ {
			if results[j].score > results[i].score {
				results[i], results[j] = results[j], results[i]
			}
		}
	}

	var matchList []Match
	for _, r := range results {
		matchList = append(matchList, Match{
			SongID:     r.entry.ID,
			SongTitle:  r.entry.Title,
			SongArtist: r.entry.Artist,
			Timestamp:  r.timestamp,
			Score:      r.score,
		})
	}

	return matchList, time.Since(start), nil
}
