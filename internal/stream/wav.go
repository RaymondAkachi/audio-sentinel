package stream

import (
	"encoding/binary"
	"errors"
	"io"
	"os"
)

// WavInfo holds the decoded PCM metadata and mono float64 samples in [-1, 1].
type WavInfo struct {
	SampleRate int
	Channels   int
	Bits       int
	Duration   float64
	Samples    []float64 // interleaved-to-mono mix, normalized
}

// ReadWAV reads a 16-bit PCM WAV file and returns a mono float64 mix.
func ReadWAV(path string) (*WavInfo, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()

	var riff [4]byte
	if _, err := io.ReadFull(f, riff[:]); err != nil || string(riff[:]) != "RIFF" {
		return nil, errors.New("not a RIFF file")
	}
	var fileSize uint32
	if err := binary.Read(f, binary.LittleEndian, &fileSize); err != nil {
		return nil, err
	}
	var wave [4]byte
	if _, err := io.ReadFull(f, wave[:]); err != nil || string(wave[:]) != "WAVE" {
		return nil, errors.New("not a WAVE file")
	}

	var sampleRate, channels, bits int
	var data []byte

	for {
		var chunkID [4]byte
		if _, err := io.ReadFull(f, chunkID[:]); err != nil {
			break
		}
		var chunkSize uint32
		if err := binary.Read(f, binary.LittleEndian, &chunkSize); err != nil {
			break
		}
		switch string(chunkID[:]) {
		case "fmt ":
			fmtData := make([]byte, chunkSize)
			if _, err := io.ReadFull(f, fmtData); err != nil {
				return nil, err
			}
			audioFormat := binary.LittleEndian.Uint16(fmtData[0:2])
			if audioFormat != 1 {
				return nil, errors.New("only PCM WAV is supported")
			}
			channels = int(binary.LittleEndian.Uint16(fmtData[2:4]))
			sampleRate = int(binary.LittleEndian.Uint32(fmtData[4:8]))
			bits = int(binary.LittleEndian.Uint16(fmtData[14:16]))
		case "data":
			data = make([]byte, chunkSize)
			if _, err := io.ReadFull(f, data); err != nil {
				return nil, err
			}
		default:
			if _, err := f.Seek(int64(chunkSize), io.SeekCurrent); err != nil {
				return nil, err
			}
		}
	}

	if len(data) == 0 {
		return nil, errors.New("no data chunk found")
	}
	if bits != 16 {
		return nil, errors.New("only 16-bit PCM is supported")
	}

	bytesPerSample := 2
	bytesPerFrame := bytesPerSample * channels
	numFrames := len(data) / bytesPerFrame
	samples := make([]float64, 0, numFrames)
	for i := 0; i < numFrames; i++ {
		frameStart := i * bytesPerFrame
		var sum int32
		for c := 0; c < channels; c++ {
			off := frameStart + c*bytesPerSample
			val := int16(binary.LittleEndian.Uint16(data[off : off+2]))
			sum += int32(val)
		}
		samples = append(samples, float64(sum)/float64(channels)/32768.0)
	}

	return &WavInfo{
		SampleRate: sampleRate,
		Channels:   channels,
		Bits:       bits,
		Duration:   float64(numFrames) / float64(sampleRate),
		Samples:    samples,
	}, nil
}
