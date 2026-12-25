package fingerprint

import (
	"testing"
)

func TestFingerprint_GeneratesMapFromPeaks(t *testing.T) {
	peaks := []Peak{
		{Freq: 440.0, Time: 0.1},
		{Freq: 880.0, Time: 0.2},
		{Freq: 1320.0, Time: 0.3},
	}
	fp := Fingerprint(peaks, 1)

	if len(fp) == 0 {
		t.Fatal("expected non-empty fingerprint map")
	}

	// Each peak pairs with subsequent peaks within targetZoneSize
	// peak 0 pairs with peak 1 and 2, peak 1 pairs with peak 2 = 3 entries
	if len(fp) != 3 {
		t.Errorf("expected 3 fingerprints, got %d", len(fp))
	}

	for addr, c := range fp {
		if c.SongID != 1 {
			t.Errorf("couple SongID should be 1, got %d", c.SongID)
		}
		if c.AnchorTimeMs == 0 {
			t.Error("couple AnchorTimeMs should not be 0")
		}
		if addr == 0 {
			t.Error("address should not be 0")
		}
	}
}

func TestFingerprint_EmptyPeaks(t *testing.T) {
	fp := Fingerprint(nil, 1)
	if len(fp) != 0 {
		t.Errorf("expected empty map, got %d entries", len(fp))
	}
}

func TestMatchWatchlist_FindsMatch(t *testing.T) {
	entry := WatchEntry{
		ID:      1,
		Title:   "Test Song",
		Artist:  "Test Artist",
		Active:  true,
		Fingerprint: map[uint32]uint32{
			100: 500,
			200: 600,
			300: 700,
		},
	}

	sampleFP := map[uint32]uint32{
		100: 550,
		200: 650,
		300: 750,
	}

	matches, _, err := MatchWatchlist(sampleFP, []WatchEntry{entry}, 1.0)
	if err != nil {
		t.Fatalf("MatchWatchlist error: %v", err)
	}
	if len(matches) == 0 {
		t.Fatal("expected at least one match")
	}
	if matches[0].SongID != 1 {
		t.Errorf("expected SongID 1, got %d", matches[0].SongID)
	}
	if matches[0].Score < 1.0 {
		t.Errorf("expected score >= 1.0, got %f", matches[0].Score)
	}
}

func TestMatchWatchlist_BelowThreshold(t *testing.T) {
	entry := WatchEntry{
		ID:      1,
		Title:   "Test Song",
		Artist:  "Test Artist",
		Active:  true,
		Fingerprint: map[uint32]uint32{
			100: 500,
		},
	}

	sampleFP := map[uint32]uint32{
		999: 550, // different address, no overlap
	}

	matches, _, err := MatchWatchlist(sampleFP, []WatchEntry{entry}, 10.0)
	if err != nil {
		t.Fatalf("MatchWatchlist error: %v", err)
	}
	if len(matches) != 0 {
		t.Errorf("expected no matches below threshold, got %d", len(matches))
	}
}

func TestMatchWatchList_InactiveEntrySkipped(t *testing.T) {
	entry := WatchEntry{
		ID:      1,
		Title:   "Test Song",
		Artist:  "Test Artist",
		Active:  false,
		Fingerprint: map[uint32]uint32{
			100: 500,
		},
	}

	sampleFP := map[uint32]uint32{
		100: 550,
	}

	matches, _, err := MatchWatchlist(sampleFP, []WatchEntry{entry}, 1.0)
	if err != nil {
		t.Fatalf("MatchWatchlist error: %v", err)
	}
	if len(matches) != 0 {
		t.Errorf("expected no matches for inactive entry, got %d", len(matches))
	}
}

func TestAnalyzeRelativeTiming_ClustersByOffset(t *testing.T) {
	matches := map[uint32][]timePair{
		1: {
			{1000, 1000}, // offset 0
			{1100, 1100}, // offset 0
			{1200, 1200}, // offset 0
			{2000, 2500}, // offset 500 -> bucket 5
		},
		2: {
			{1000, 1200}, // offset 200 -> bucket 2
			{1100, 1300}, // offset 200 -> bucket 2
		},
	}

	scores := analyzeRelativeTiming(matches)

	if scores[1] != 3.0 {
		t.Errorf("expected song 1 score 3.0, got %f", scores[1])
	}
	if scores[2] != 2.0 {
		t.Errorf("expected song 2 score 2.0, got %f", scores[2])
	}
}
