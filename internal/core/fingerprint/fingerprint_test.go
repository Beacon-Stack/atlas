package fingerprint

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"
)

func write(t *testing.T, name string, data []byte) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), name)
	if err := os.WriteFile(p, data, 0o600); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestSample(t *testing.T) {
	big := bytes.Repeat([]byte("0123456789abcdef"), 5*sampleSize/16) // 5 MiB
	a, err := Sample(write(t, "a.mkv", big))
	if err != nil || len(a) != 32 {
		t.Fatalf("Sample = %q, %v", a, err)
	}
	if b, _ := Sample(write(t, "b.mkv", big)); b != a {
		t.Error("two copies of the same bytes differ")
	}

	// A change inside each sampled region is seen.
	for _, off := range []int{10, len(big) / 2, len(big) - 10} {
		changed := bytes.Clone(big)
		changed[off] ^= 0xff
		if c, _ := Sample(write(t, "c.mkv", changed)); c == a {
			t.Errorf("a change at byte %d went unseen", off)
		}
	}
	// The same samples with a different length are a different file.
	if d, _ := Sample(write(t, "d.mkv", append(bytes.Clone(big), big[:16]...))); d == a {
		t.Error("a longer file with the same pattern matched")
	}

	small := []byte("tiny file")
	s1, err := Sample(write(t, "s.mkv", small))
	if err != nil {
		t.Fatal(err)
	}
	if s2, _ := Sample(write(t, "s2.mkv", []byte("tiny fiLe"))); s2 == s1 {
		t.Error("small files are hashed whole; a change must show")
	}
	if e, err := Sample(write(t, "e.mkv", nil)); err != nil || e == "" {
		t.Errorf("empty file: %q, %v", e, err)
	}
	if _, err := Sample(filepath.Join(t.TempDir(), "missing.mkv")); err == nil {
		t.Error("a missing file must be an error")
	}
}
