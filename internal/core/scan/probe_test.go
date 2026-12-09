package scan

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/beacon-stack/atlas/internal/core/mediaprobe"
)

// fakeProber answers from a function and counts its calls.
type fakeProber struct {
	mu    sync.Mutex
	calls []string
	fn    func(path string) (mediaprobe.Result, error)
}

func (f *fakeProber) Available() bool { return true }

func (f *fakeProber) Probe(_ context.Context, path string) (mediaprobe.Result, []byte, error) {
	f.mu.Lock()
	f.calls = append(f.calls, path)
	f.mu.Unlock()
	res, err := f.fn(path)
	if err != nil {
		return mediaprobe.Result{}, nil, err
	}
	return res, []byte(`{"format":{}}`), nil
}

func (f *fakeProber) reset() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	n := len(f.calls)
	f.calls = nil
	return n
}

var uhd = mediaprobe.Result{
	Container: "mkv", DurationMs: 7200000, Bitrate: 50000000, Chapters: 12,
	Streams: []mediaprobe.Stream{
		{Index: 0, Kind: mediaprobe.KindVideo, Codec: "hevc", Width: 3840, Height: 2160, BitDepth: 10, FPS: 23.976, HDR: mediaprobe.HDRDolbyVision, DVProfile: 7},
		{Index: 1, Kind: mediaprobe.KindAudio, Codec: "truehd", Channels: 8, Atmos: true, Language: "eng", Default: true},
		{Index: 2, Kind: mediaprobe.KindAudio, Codec: "ac3", Channels: 6, Language: "fre"},
		{Index: 3, Kind: mediaprobe.KindSubtitle, Codec: "subrip", Language: "eng", Text: true},
	},
}

func TestProbe_RecordsDetailsOnceAndAgainWhenTheFileChanges(t *testing.T) {
	e := newEnv(t, 3)
	// Subtitles and pictures are not read with ffprobe.
	if err := os.WriteFile(filepath.Join(e.lib, "Movie 00 (2020)", "Movie 00.en.srt"), []byte("s"), 0o600); err != nil {
		t.Fatal(err)
	}
	p := &fakeProber{fn: func(string) (mediaprobe.Result, error) { return uhd, nil }}
	e.s.SetProber(p, 2)

	e.scan()
	if n := p.reset(); n != 3 {
		t.Fatalf("probed %d files; want the 3 videos", n)
	}
	f := e.rows()["Movie 01 (2020)/Movie 01.mkv"]
	if f.ProbeState != "ok" || f.Resolution != "2160p" || f.VideoCodec != "hevc" || f.Hdr != "dv" || f.Atmos != 1 ||
		f.AudioCodec != "truehd" || f.AudioLangs != "eng,fre" || f.SubtitleLangs != "eng" || f.AudioCount != 2 ||
		f.DurationMs != 7200000 || f.ChapterCount != 12 {
		t.Errorf("file summary = %+v", f)
	}
	streams, err := e.q.ListStreamsByFile(context.Background(), f.ID)
	if err != nil || len(streams) != 4 {
		t.Fatalf("streams = %d, %v; want 4", len(streams), err)
	}
	if streams[0].DvProfile != 7 || streams[1].Atmos != 1 || streams[3].TextBased != 1 {
		t.Errorf("streams = %+v", streams)
	}
	if raw, err := e.q.GetProbeRaw(context.Background(), f.ID); err != nil || raw == "" {
		t.Errorf("raw output not kept: %q, %v", raw, err)
	}

	e.scan()
	if n := p.reset(); n != 0 {
		t.Errorf("an unchanged library was probed again (%d files)", n)
	}

	// A file that changes is read again, with fewer tracks this time.
	if err := os.WriteFile(filepath.Join(e.lib, "Movie 01 (2020)", "Movie 01.mkv"), []byte("a different video"), 0o600); err != nil {
		t.Fatal(err)
	}
	p.fn = func(string) (mediaprobe.Result, error) {
		return mediaprobe.Result{Container: "mkv", Streams: uhd.Streams[:2]}, nil
	}
	e.scan()
	if n := p.reset(); n != 1 {
		t.Fatalf("probed %d files after one changed; want 1", n)
	}
	if streams, _ := e.q.ListStreamsByFile(context.Background(), f.ID); len(streams) != 2 {
		t.Errorf("old tracks were kept: %d streams; want 2", len(streams))
	}
}

func TestProbe_UnreadableFileIsRecordedAndLeftAloneForAWhile(t *testing.T) {
	e := newEnv(t, 3)
	p := &fakeProber{fn: func(path string) (mediaprobe.Result, error) {
		if strings.Contains(path, "Movie 02") {
			return mediaprobe.Result{}, errors.New("ffprobe could not read the file: Invalid data found when processing input")
		}
		return uhd, nil
	}}
	e.s.SetProber(p, 2)
	e.scan()

	rows := e.rows()
	bad := rows["Movie 02 (2020)/Movie 02.mkv"]
	if bad.ProbeState != "failed" || !strings.Contains(bad.ProbeError, "Invalid data") || bad.Resolution != "" {
		t.Errorf("unreadable file = state %q, error %q, resolution %q", bad.ProbeState, bad.ProbeError, bad.Resolution)
	}
	if rows["Movie 00 (2020)/Movie 00.mkv"].ProbeState != "ok" {
		t.Error("one unreadable file must not stop the others")
	}

	p.reset()
	e.scan()
	if n := p.reset(); n != 0 {
		t.Errorf("an unreadable file was tried again at once (%d calls)", n)
	}
	// A week on, it gets another try.
	e.s.now = func() time.Time { return time.Now().Add(8 * 24 * time.Hour) }
	e.scan()
	if n := p.reset(); n != 1 {
		t.Errorf("after a week: %d calls; want 1", n)
	}
}

// A share that goes offline makes every file unreadable. None of them
// may be recorded as a bad file.
func TestProbe_ShareGoingOfflineRecordsNoFailures(t *testing.T) {
	e := newEnv(t, 12)
	away := e.lib + ".offline"
	var once sync.Once
	p := &fakeProber{fn: func(string) (mediaprobe.Result, error) {
		once.Do(func() {
			if err := os.Rename(e.lib, away); err != nil {
				t.Error(err)
			}
		})
		return mediaprobe.Result{}, errors.New("ffprobe could not read the file: Input/output error")
	}}
	e.s.SetProber(p, 2)
	e.scan()

	for rel, f := range e.rows() {
		if f.ProbeState != "" {
			t.Errorf("%s: probe state %q; want nothing recorded", rel, f.ProbeState)
		}
	}
	if n := p.reset(); n == 12 {
		t.Error("the stage kept going through every file after the folder went away")
	}

	// A file that vanished on its own, in a healthy library, is not a
	// bad file either: the next walk reports it missing.
	if err := os.Rename(away, e.lib); err != nil {
		t.Fatal(err)
	}
	gone := filepath.Join(e.lib, "Movie 03 (2020)", "Movie 03.mkv")
	p.fn = func(path string) (mediaprobe.Result, error) {
		if path == gone {
			_ = os.Remove(gone)
			return mediaprobe.Result{}, errors.New("ffprobe could not read the file: No such file or directory")
		}
		return uhd, nil
	}
	e.scan()
	rows := e.rows()
	if s := rows["Movie 03 (2020)/Movie 03.mkv"].ProbeState; s != "" {
		t.Errorf("vanished file: probe state %q; want nothing recorded", s)
	}
	if s := rows["Movie 04 (2020)/Movie 04.mkv"].ProbeState; s != "ok" {
		t.Errorf("the rest of the library: probe state %q; want ok", s)
	}
}

func TestFingerprint_TakenOnceAndAgainWhenTheFileChanges(t *testing.T) {
	e := newEnv(t, 2)
	// A copy of Movie 00's bytes elsewhere in the library.
	if err := os.WriteFile(filepath.Join(e.lib, "copy.mkv"), []byte("video"), 0o600); err != nil {
		t.Fatal(err)
	}
	e.scan()
	rows := e.rows()
	a, b, c := rows["Movie 00 (2020)/Movie 00.mkv"], rows["Movie 01 (2020)/Movie 01.mkv"], rows["copy.mkv"]
	if a.SampleHash == "" || a.SampleHash != c.SampleHash || a.SampleHash != b.SampleHash {
		// The env writes the same content into every movie.
		t.Fatalf("hashes = %q %q %q; want one shared, non-empty hash", a.SampleHash, b.SampleHash, c.SampleHash)
	}
	if err := os.WriteFile(filepath.Join(e.lib, "copy.mkv"), []byte("other bytes"), 0o600); err != nil {
		t.Fatal(err)
	}
	e.scan()
	if got := e.rows()["copy.mkv"].SampleHash; got == "" || got == a.SampleHash {
		t.Errorf("after the file changed its hash is %q; want a new one", got)
	}
}
