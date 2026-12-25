// Package ingest decodes audio streams into PCM sample streams using FFmpeg.
package ingest

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"io"
	"os/exec"
	"strconv"
)

// FFmpeg decodes an audio URL/raw stream into mono float64 PCM samples
// in [-1, 1] by piping raw s16le output from ffmpeg to stdout.
type FFmpeg struct {
	URL        string
	SampleRate int
	Channels   int

	cmd    *exec.Cmd
	stdout io.ReadCloser
	errBuf bytes.Buffer
}

// New creates an FFmpeg ingestor for the given audio source.
func New(url string, sampleRate, channels int) *FFmpeg {
	return &FFmpeg{
		URL:        url,
		SampleRate: sampleRate,
		Channels:   channels,
	}
}

// Start launches ffmpeg and prepares the stdout pipe.
// ffmpeg args: -i <url> -f s16le -acodec pcm_s16le -ac <ch> -ar <rate> -
func (f *FFmpeg) Start() error {
	args := []string{
		"-hide_banner", "-nostats", "-loglevel", "error",
		"-i", f.URL,
		"-f", "s16le",
		"-acodec", "pcm_s16le",
		"-ac", strconv.Itoa(f.Channels),
		"-ar", strconv.Itoa(f.SampleRate),
		"-",
	}
	f.cmd = exec.Command("ffmpeg", args...)
	f.cmd.Stderr = &f.errBuf

	stdout, err := f.cmd.StdoutPipe()
	if err != nil {
		return fmt.Errorf("create stdout pipe: %w", err)
	}
	f.stdout = stdout

	if err := f.cmd.Start(); err != nil {
		return fmt.Errorf("start ffmpeg: %w", err)
	}
	return nil
}

// Read reads up to len(out) float64 samples from the stream.
// It blocks until at least one sample is available or the stream ends.
// Returns the number of samples filled and any error (io.EOF at end).
func (f *FFmpeg) Read(out []float64) (int, error) {
	if f.stdout == nil {
		return 0, fmt.Errorf("ffmpeg not started")
	}

	bytesPerSample := 2 // s16le
	byteBuf := make([]byte, len(out)*bytesPerSample)

	n, err := io.ReadFull(f.stdout, byteBuf)
	samples := n / bytesPerSample

	for i := 0; i < samples; i++ {
		off := i * bytesPerSample
		val := int16(binary.LittleEndian.Uint16(byteBuf[off : off+2]))
		out[i] = float64(val) / 32768.0
	}

	if err != nil {
		if err == io.ErrUnexpectedEOF && samples > 0 {
			return samples, nil
		}
		return samples, err
	}
	return samples, nil
}

// Close stops ffmpeg and releases resources.
func (f *FFmpeg) Close() error {
	var errs []error
	if f.stdout != nil {
		if e := f.stdout.Close(); e != nil {
			errs = append(errs, e)
		}
	}
	if f.cmd != nil && f.cmd.Process != nil {
		_ = f.cmd.Process.Kill()
		if e := f.cmd.Wait(); e != nil && len(errs) == 0 {
			errs = append(errs, e)
		}
	}
	if len(f.errBuf.Bytes()) > 0 && len(errs) == 0 {
		return fmt.Errorf("ffmpeg stderr: %s", stringsTrimSpace(f.errBuf.String()))
	}
	if len(errs) > 0 {
		return errs[0]
	}
	return nil
}

// IsRunning returns true if ffmpeg is still running.
func (f *FFmpeg) IsRunning() bool {
	if f.cmd == nil || f.cmd.Process == nil {
		return false
	}
	return f.cmd.ProcessState == nil || !f.cmd.ProcessState.Exited()
}

func stringsTrimSpace(s string) string {
	// Avoid importing strings just for TrimSpace in this small helper
	start := 0
	end := len(s)
	for start < end && (s[start] == ' ' || s[start] == '\t' || s[start] == '\n' || s[start] == '\r') {
		start++
	}
	for end > start && (s[end-1] == ' ' || s[end-1] == '\t' || s[end-1] == '\n' || s[end-1] == '\r') {
		end--
	}
	return s[start:end]
}
