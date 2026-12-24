package fingerprint

import (
	"sort"
	"time"
)

const (
	maxFreqBits    = 9
	maxDeltaBits   = 14
	targetZoneSize = 5
)

// Fingerprint builds a hash -> couple map from a list of peaks.
// Each hash (address) encodes the anchor frequency, target frequency, and the
// delta time between them, forming a time-invariant fingerprint of the audio.
func Fingerprint(peaks []Peak, songID uint32) map[uint32]Couple {
	fingerprints := make(map[uint32]Couple)
	for i, anchor := range peaks {
		for j := i + 1; j < len(peaks) && j <= i+targetZoneSize; j++ {
			target := peaks[j]
			address := createAddress(anchor, target)
			fingerprints[address] = Couple{
				AnchorTimeMs: uint32(anchor.Time * 1000),
				SongID:       songID,
			}
		}
	}
	return fingerprints
}

// createAddress hashes a (anchor, target) peak pair into a 32-bit integer:
// [anchor freq (9 bits)] [target freq (9 bits)] [delta time ms (14 bits)].
func createAddress(anchor, target Peak) uint32 {
	anchorFreqBin := uint32(anchor.Freq / 10)
	targetFreqBin := uint32(target.Freq / 10)
	deltaMsRaw := uint32((target.Time - anchor.Time) * 1000)

	anchorBits := anchorFreqBin & ((1 << maxFreqBits) - 1)
	targetBits := targetFreqBin & ((1 << maxFreqBits) - 1)
	deltaBits := deltaMsRaw & ((1 << maxDeltaBits) - 1)

	return (anchorBits << 23) | (targetBits << 14) | deltaBits
}

// timePair holds one (sample time, db time) observation for a song.
type timePair [2]uint32

// FindMatches finds songs whose stored fingerprints overlap with the sample
// fingerprint, scoring them by the consistency of their relative timing.
func FindMatches(sampleFingerprint map[uint32]uint32,
	getCouples func([]uint32) (map[uint32][]Couple, error),
	getSong func(uint32) (string, string, bool)) ([]Match, time.Duration, error) {

	start := time.Now()

	addresses := make([]uint32, 0, len(sampleFingerprint))
	for address := range sampleFingerprint {
		addresses = append(addresses, address)
	}

	couplesByAddress, err := getCouples(addresses)
	if err != nil {
		return nil, time.Since(start), err
	}

	matches := make(map[uint32][]timePair)     // songID -> [(sampleTimeMs, dbTimeMs)]
	earliest := make(map[uint32]uint32)        // songID -> earliest db timestamp

	for address, couples := range couplesByAddress {
		sampleTime := sampleFingerprint[address]
		for _, c := range couples {
			matches[c.SongID] = append(matches[c.SongID], timePair{sampleTime, c.AnchorTimeMs})
			if existing, ok := earliest[c.SongID]; !ok || c.AnchorTimeMs < existing {
				earliest[c.SongID] = c.AnchorTimeMs
			}
		}
	}

	scores := analyzeRelativeTiming(matches)

	var result []Match
	for songID, score := range scores {
		title, artist, ok := getSong(songID)
		if !ok {
			continue
		}
		result = append(result, Match{
			SongID:     songID,
			SongTitle:  title,
			SongArtist: artist,
			Timestamp:  earliest[songID],
			Score:      score,
		})
	}

	sort.Slice(result, func(i, j int) bool {
		return result[i].Score > result[j].Score
	})

	return result, time.Since(start), nil
}

// analyzeRelativeTiming scores each song by the largest cluster of matching
// time offsets (binned to 100 ms), which is robust to small playback drift.
func analyzeRelativeTiming(matches map[uint32][]timePair) map[uint32]float64 {
	scores := make(map[uint32]float64)
	for songID, times := range matches {
		offsetBuckets := make(map[int32]int)
		for _, tp := range times {
			offset := int32(tp[1]) - int32(tp[0])
			offsetBuckets[offset/100]++
		}
		maxCount := 0
		for _, c := range offsetBuckets {
			if c > maxCount {
				maxCount = c
			}
		}
		scores[songID] = float64(maxCount)
	}
	return scores
}
