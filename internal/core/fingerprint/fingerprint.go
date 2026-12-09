// Package fingerprint makes a cheap identity for a file: a hash of its
// size and three samples of its bytes. It reads at most 3 MiB, so it is
// quick even over a network share, and two files that agree on it are
// almost certainly the same bytes. "Almost" matters: before anything is
// deleted as an identical copy, the whole file must be compared.
package fingerprint

import (
	"crypto/sha256"
	"encoding/hex"
	"io"
	"os"
	"strconv"
)

// sampleSize is how much is read at the start, middle and end.
const sampleSize = 1 << 20

// Sample returns the sampled hash of the file at path: 32 hex digits.
func Sample(path string) (string, error) {
	f, err := os.Open(path) //nolint:gosec // the path comes from the scan, inside a library folder
	if err != nil {
		return "", err
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return "", err
	}
	size := info.Size()
	h := sha256.New()
	_, _ = h.Write([]byte(strconv.FormatInt(size, 10) + ":"))
	if size <= 3*sampleSize {
		if _, err := io.Copy(h, f); err != nil {
			return "", err
		}
	} else {
		buf := make([]byte, sampleSize)
		for _, off := range []int64{0, (size - sampleSize) / 2, size - sampleSize} {
			if _, err := io.ReadFull(io.NewSectionReader(f, off, sampleSize), buf); err != nil {
				return "", err
			}
			_, _ = h.Write(buf)
		}
	}
	return hex.EncodeToString(h.Sum(nil))[:32], nil
}
