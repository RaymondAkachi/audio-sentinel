package fingerprint

// Peak is a significant time-frequency point extracted from a spectrogram.
type Peak struct {
	Freq float64 // Frequency in Hz
	Time float64 // Time in seconds
}

// Couple is a stored fingerprint entry: address -> anchor time + song id.
type Couple struct {
	AnchorTimeMs uint32
	SongID       uint32
}

// Match is the result of matching a sample fingerprint against the store.
type Match struct {
	SongID     uint32
	SongTitle  string
	SongArtist string
	Timestamp  uint32
	Score      float64
}
