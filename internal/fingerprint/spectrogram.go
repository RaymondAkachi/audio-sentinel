package fingerprint

import (
	"errors"
	"math"
	"math/cmplx"
)

const (
	dspRatio   = 4
	windowSize = 1024
	maxFreq    = 5000.0 // 5 kHz
	hopSize    = windowSize / 2
)

// Spectrogram computes a magnitude spectrogram from PCM samples.
// It low-pass filters, downsamples, applies a Hanning windowed STFT, and
// returns one magnitude frame per hop.
func Spectrogram(samples []float64, sampleRate int) ([][]float64, error) {
	if len(samples) < windowSize {
		return nil, errors.New("not enough samples for one window")
	}

	filtered := lowPassFilter(maxFreq, float64(sampleRate), samples)

	downsampled, err := downsample(filtered, sampleRate, sampleRate/dspRatio)
	if err != nil {
		return nil, err
	}

	window := make([]float64, windowSize)
	for i := range window {
		theta := 2 * math.Pi * float64(i) / float64(windowSize-1)
		window[i] = 0.5 - 0.5*math.Cos(theta) // Hanning
	}

	spectrogram := make([][]float64, 0)
	for start := 0; start+windowSize <= len(downsampled); start += hopSize {
		frame := make([]float64, windowSize)
		copy(frame, downsampled[start:start+windowSize])
		for j := range frame {
			frame[j] *= window[j]
		}
		fftResult := FFT(frame)
		magnitude := make([]float64, len(fftResult)/2)
		for j := range magnitude {
			magnitude[j] = cmplx.Abs(fftResult[j])
		}
		spectrogram = append(spectrogram, magnitude)
	}
	return spectrogram, nil
}

// lowPassFilter applies a first-order low-pass filter with the given cutoff.
func lowPassFilter(cutoffFrequency, sampleRate float64, input []float64) []float64 {
	rc := 1.0 / (2 * math.Pi * cutoffFrequency)
	dt := 1.0 / sampleRate
	alpha := dt / (rc + dt)

	filtered := make([]float64, len(input))
	var prev float64
	for i, x := range input {
		if i == 0 {
			filtered[i] = x * alpha
		} else {
			filtered[i] = alpha*x + (1-alpha)*prev
		}
		prev = filtered[i]
	}
	return filtered
}

// downsample averages blocks of the input to reach the target sample rate.
func downsample(input []float64, original, target int) ([]float64, error) {
	if original <= 0 || target <= 0 {
		return nil, errors.New("sample rates must be positive")
	}
	if target > original {
		return nil, errors.New("target sample rate must not exceed original")
	}
	ratio := original / target
	out := make([]float64, 0, len(input)/ratio)
	for i := 0; i < len(input); i += ratio {
		end := i + ratio
		if end > len(input) {
			end = len(input)
		}
		var sum float64
		for j := i; j < end; j++ {
			sum += input[j]
		}
		out = append(out, sum/float64(end-i))
	}
	return out, nil
}

// bands are logarithmic frequency bands used to select the strongest peak per band.
var bands = []struct{ min, max int }{
	{0, 10}, {10, 20}, {20, 40}, {40, 80}, {80, 160}, {160, 512},
}

// ExtractPeaks finds the strongest spectral peak in each frequency band per frame.
func ExtractPeaks(spectrogram [][]float64, audioDuration float64, sampleRate int) []Peak {
	if len(spectrogram) == 0 {
		return nil
	}

	effectiveSampleRate := float64(sampleRate) / float64(dspRatio)
	freqResolution := effectiveSampleRate / float64(windowSize)
	frameDuration := audioDuration / float64(len(spectrogram))

	var peaks []Peak
	for frameIdx, frame := range spectrogram {
		type bandMax struct {
			mag    float64
			freqHz float64
		}
		bandMaxes := make([]bandMax, 0, len(bands))
		for _, b := range bands {
			maxMag := 0.0
			maxIdx := b.min
			for idx, mag := range frame[b.min:b.max] {
				if mag > maxMag {
					maxMag = mag
					maxIdx = b.min + idx
				}
			}
			bandMaxes = append(bandMaxes, bandMax{mag: maxMag, freqHz: float64(maxIdx) * freqResolution})
		}

		var sum float64
		for _, bm := range bandMaxes {
			sum += bm.mag
		}
		avg := sum / float64(len(bandMaxes))

		peakTime := float64(frameIdx) * frameDuration
		for _, bm := range bandMaxes {
			if bm.mag > avg {
				peaks = append(peaks, Peak{Time: peakTime, Freq: bm.freqHz})
			}
		}
	}
	return peaks
}
