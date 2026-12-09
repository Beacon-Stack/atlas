package mediaprobe

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
)

func parseFixture(t *testing.T, name string) Result {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("testdata", name))
	if err != nil {
		t.Fatal(err)
	}
	r, err := Parse(b)
	if err != nil {
		t.Fatal(err)
	}
	return r
}

// Recorded from a real UHD remux with ffprobe 6.1.
func TestParse_DolbyVisionRemux(t *testing.T) {
	r := parseFixture(t, "uhd_dolby_vision.json")
	if r.Container != "mkv" || r.DurationMs != 7824768 || r.Bitrate != 88663729 || r.Chapters != 3 {
		t.Errorf("format = %q %d ms %d b/s %d chapters", r.Container, r.DurationMs, r.Bitrate, r.Chapters)
	}
	if len(r.Streams) != 7 {
		t.Fatalf("got %d streams; want 7", len(r.Streams))
	}
	v := r.Streams[0]
	if v.Kind != KindVideo || v.Codec != "hevc" || v.Width != 3840 || v.Height != 2160 || v.BitDepth != 10 ||
		v.FPS != 23.976 || v.HDR != HDRDolbyVision || v.DVProfile != 7 || v.Bitrate != 81813111 {
		t.Errorf("video = %+v", v)
	}
	atmos := r.Streams[2]
	if atmos.Codec != "truehd" || !atmos.Atmos || atmos.Channels != 8 || atmos.ChannelLayout != "7.1" || atmos.Language != "eng" {
		t.Errorf("atmos track = %+v", atmos)
	}
	if c := r.Streams[3]; !c.Commentary {
		t.Errorf("commentary track not recognised: %+v", c)
	}
	if s := r.Streams[5]; s.Kind != KindSubtitle || !s.Text || !s.HearingImpaired {
		t.Errorf("SDH text subtitle = %+v", s)
	}
	if s := r.Streams[6]; s.Text {
		t.Errorf("PGS must not count as text: %+v", s)
	}

	s := r.Summary()
	want := Summary{
		VideoCodec: "hevc", Width: 3840, Height: 2160, Resolution: "2160p", HDR: HDRDolbyVision, BitDepth: 10, FPS: 23.976,
		// The default track is the mono FLAC, not the first-best one.
		AudioCodec: "flac", AudioChannels: 1, Atmos: true,
		AudioLangs: []string{"eng"}, SubtitleLangs: []string{"eng"}, AudioCount: 3, SubtitleCount: 3,
	}
	if !reflect.DeepEqual(s, want) {
		t.Errorf("summary =\n %+v\nwant\n %+v", s, want)
	}
}

func TestParse_HDR10(t *testing.T) {
	s := parseFixture(t, "uhd_hdr10.json").Summary()
	if s.HDR != HDR10 || s.AudioCodec != "dts" || s.AudioProfile != "DTS-HD MA" || s.AudioChannels != 6 || s.Atmos {
		t.Errorf("summary = %+v", s)
	}
}

func TestParse_OddFiles(t *testing.T) {
	r, err := Parse([]byte(`{"format":{"format_name":"mov,mp4,m4a,3gp,3g2,mj2","duration":"61.5","bit_rate":"N/A"},"streams":[
		{"index":0,"codec_type":"video","codec_name":"mjpeg","width":600,"height":900,"disposition":{"attached_pic":1}},
		{"index":1,"codec_type":"video","codec_name":"h264","width":1920,"height":800,"pix_fmt":"yuv420p","avg_frame_rate":"0/0","r_frame_rate":"25/1","color_transfer":"arib-std-b67","bit_rate":"5000000"},
		{"index":2,"codec_type":"audio","codec_name":"eac3","profile":"Dolby Digital Plus + Dolby Atmos","channels":6,"tags":{"language":"UND"}},
		{"index":3,"codec_type":"audio","codec_name":"aac","channels":2,"disposition":{"default":1},"tags":{"LANGUAGE":"Fre"}},
		{"index":4,"codec_type":"subtitle","codec_name":"mov_text","tags":{"title":"English (Forced)","language":"eng"}},
		{"index":5,"codec_type":"attachment","codec_name":"ttf"},
		{"index":6,"codec_type":"data","codec_name":"bin_data"}
	]}`))
	if err != nil {
		t.Fatal(err)
	}
	if r.Container != "mp4" || r.DurationMs != 61500 || r.Bitrate != 0 {
		t.Errorf("format = %+v", r)
	}
	if len(r.Streams) != 4 {
		t.Fatalf("got %d streams; cover art, attachments and data tracks must be left out", len(r.Streams))
	}
	if v := r.Streams[0]; v.Codec != "h264" || v.FPS != 25 || v.BitDepth != 8 || v.HDR != HDRHLG || v.Bitrate != 5000000 {
		t.Errorf("video = %+v", v)
	}
	if a := r.Streams[1]; a.Language != "" || !a.Atmos {
		t.Errorf(`"UND" is no language, and E-AC-3 can carry Atmos: %+v`, a)
	}
	if sub := r.Streams[3]; !sub.Forced || !sub.Text {
		t.Errorf("forced from the title: %+v", sub)
	}
	s := r.Summary()
	if s.Resolution != "1080p" || s.AudioCodec != "aac" || !reflect.DeepEqual(s.AudioLangs, []string{"fre"}) {
		t.Errorf("summary = %+v", s)
	}

	if _, err := Parse([]byte("not json")); err == nil {
		t.Error("garbage must be an error")
	}
}

func TestResolution(t *testing.T) {
	for _, c := range []struct {
		w, h int
		want string
	}{
		{3840, 2160, "2160p"}, {3840, 1600, "2160p"}, {1920, 1080, "1080p"}, {1920, 800, "1080p"}, {1440, 1080, "1080p"},
		{1280, 720, "720p"}, {1280, 534, "720p"}, {720, 576, "576p"}, {720, 480, "480p"}, {640, 360, "SD"}, {0, 0, ""},
	} {
		if got := Resolution(c.w, c.h); got != c.want {
			t.Errorf("Resolution(%d, %d) = %q; want %q", c.w, c.h, got, c.want)
		}
	}
}

func TestProbe_Guards(t *testing.T) {
	if _, _, err := New("", 0).Probe(context.Background(), "/x.mkv"); err != ErrUnavailable {
		t.Errorf("no binary: err = %v", err)
	}
	if _, _, err := New("ffprobe", 0).Probe(context.Background(), "-version"); err == nil {
		t.Error("a relative path must be refused")
	}
}

// Needs ffprobe; skipped where it is not installed.
func TestProbe_FileThatIsNotMedia(t *testing.T) {
	bin, err := exec.LookPath("ffprobe")
	if err != nil {
		t.Skip("ffprobe not installed")
	}
	path := filepath.Join(t.TempDir(), "broken.mkv")
	if err := os.WriteFile(path, []byte("this is not a video"), 0o600); err != nil {
		t.Fatal(err)
	}
	_, _, err = New(bin, 20*time.Second).Probe(context.Background(), path)
	if err == nil {
		t.Fatal("a text file must not probe")
	}
	if strings.Contains(err.Error(), path) {
		t.Errorf("the error repeats the path: %v", err)
	}
}
