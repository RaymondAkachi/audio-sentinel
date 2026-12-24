package fingerprint

import "math"

// FFT computes the radix-2 Cooley-Tukey Fast Fourier Transform of the input
// signal, converting it from the time domain to the frequency domain.
// Input length must be a power of two.
func FFT(input []float64) []complex128 {
	n := len(input)
	complexArray := make([]complex128, n)
	for i, v := range input {
		complexArray[i] = complex(v, 0)
	}
	return recursiveFFT(complexArray)
}

func recursiveFFT(a []complex128) []complex128 {
	n := len(a)
	if n <= 1 {
		return a
	}
	even := make([]complex128, n/2)
	odd := make([]complex128, n/2)
	for i := 0; i < n/2; i++ {
		even[i] = a[2*i]
		odd[i] = a[2*i+1]
	}
	even = recursiveFFT(even)
	odd = recursiveFFT(odd)

	out := make([]complex128, n)
	for k := 0; k < n/2; k++ {
		t := complex(math.Cos(-2*math.Pi*float64(k)/float64(n)), math.Sin(-2*math.Pi*float64(k)/float64(n)))
		out[k] = even[k] + t*odd[k]
		out[k+n/2] = even[k] - t*odd[k]
	}
	return out
}
