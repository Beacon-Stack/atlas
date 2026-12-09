// Package mediaprobe reads what a media file contains with ffprobe: its
// container, length, and every video, audio and subtitle track.
package mediaprobe

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

// ErrUnavailable means ffprobe was not found.
var ErrUnavailable = errors.New("ffprobe is not available")

// Track kinds.
const (
	KindVideo    = "video"
	KindAudio    = "audio"
	KindSubtitle = "subtitle"
)

// HDR kinds. HDR10+ is not told apart from HDR10: its marker is in the
// frames, which this package does not read.
const (
	HDRDolbyVision = "dv"
	HDR10          = "hdr10"
	HDRHLG         = "hlg"
)

// Stream is one track of a file.
type Stream struct {
	// Index is the track's index inside the file.
	Index   int
	Kind    string
	Codec   string // ffprobe's codec name: "hevc", "truehd", "subrip"
	Profile string // "Main 10", "DTS-HD MA"
	// Language is the track's tag in lower case, as written in the file
	// ("eng", "fre"). Empty when untagged or "und".
	Language        string
	Title           string
	Default         bool
	Forced          bool
	HearingImpaired bool
	Commentary      bool
	// Bitrate is in bits per second; 0 when the file does not say.
	Bitrate int64

	// Video.
	Width, Height int
	FPS           float64
	BitDepth      int
	HDR           string // "", HDRDolbyVision, HDR10 or HDRHLG
	DVProfile     int    // Dolby Vision profile, 0 when not Dolby Vision

	// Audio.
	Channels      int
	ChannelLayout string
	Atmos         bool

	// Text is false for picture-based subtitles (PGS, VobSub).
	Text bool
}

// Result is what a file contains.
type Result struct {
	Container  string // "mkv", "mp4", "ts", or ffprobe's own name
	DurationMs int64
	Bitrate    int64 // bits per second, whole file
	Chapters   int
	Streams    []Stream
}

// Summary is the part of a Result shown in lists.
type Summary struct {
	// From the first video track.
	VideoCodec    string
	Width, Height int
	Resolution    string // "2160p", "1080p", "720p", "576p", "480p", "SD"
	HDR           string
	BitDepth      int
	FPS           float64
	// From the default audio track, or the first.
	AudioCodec    string
	AudioProfile  string
	AudioChannels int
	// Atmos is true when any audio track carries Dolby Atmos.
	Atmos bool
	// Distinct languages in track order.
	AudioLangs    []string
	SubtitleLangs []string
	AudioCount    int
	SubtitleCount int
}

// Summary picks the headline facts out of the tracks.
func (r Result) Summary() Summary {
	var s Summary
	var audio *Stream
	for i := range r.Streams {
		st := &r.Streams[i]
		switch st.Kind {
		case KindVideo:
			if s.VideoCodec == "" {
				s.VideoCodec, s.Width, s.Height = st.Codec, st.Width, st.Height
				s.Resolution = Resolution(st.Width, st.Height)
				s.HDR, s.BitDepth, s.FPS = st.HDR, st.BitDepth, st.FPS
			}
		case KindAudio:
			s.AudioCount++
			s.Atmos = s.Atmos || st.Atmos
			s.AudioLangs = addOnce(s.AudioLangs, st.Language)
			if audio == nil || (st.Default && !audio.Default) {
				audio = st
			}
		case KindSubtitle:
			s.SubtitleCount++
			s.SubtitleLangs = addOnce(s.SubtitleLangs, st.Language)
		}
	}
	if audio != nil {
		s.AudioCodec, s.AudioProfile, s.AudioChannels = audio.Codec, audio.Profile, audio.Channels
	}
	return s
}

func addOnce(list []string, v string) []string {
	if v == "" {
		return list
	}
	for _, x := range list {
		if x == v {
			return list
		}
	}
	return append(list, v)
}

// Resolution names a frame size the way release names do. Width counts
// as much as height, so a 1920x800 widescreen film is still "1080p".
func Resolution(width, height int) string {
	switch {
	case width <= 0 || height <= 0:
		return ""
	case width >= 3800 || height >= 2000:
		return "2160p"
	case width >= 1900 || height >= 1000:
		return "1080p"
	case width >= 1260 || height >= 700:
		return "720p"
	case height >= 560:
		return "576p"
	case width >= 700 || height >= 400:
		return "480p"
	default:
		return "SD"
	}
}

// Prober runs ffprobe. One built with an empty path reports
// ErrUnavailable.
type Prober struct {
	path    string
	timeout time.Duration
}

// New returns a Prober using the ffprobe binary at path. timeout bounds
// one file; zero means one minute.
func New(path string, timeout time.Duration) *Prober {
	if timeout <= 0 {
		timeout = time.Minute
	}
	return &Prober{path: path, timeout: timeout}
}

// Available reports whether ffprobe can be run.
func (p *Prober) Available() bool { return p != nil && p.path != "" }

// Probe reads one file. It returns the parsed result and ffprobe's own
// JSON. path must be absolute and already checked against the library
// folders.
func (p *Prober) Probe(ctx context.Context, path string) (Result, []byte, error) {
	if !p.Available() {
		return Result{}, nil, ErrUnavailable
	}
	if !filepath.IsAbs(path) {
		// An absolute path cannot be mistaken for an ffprobe option.
		return Result{}, nil, errors.New("mediaprobe: an absolute path is required")
	}
	ctx, cancel := context.WithTimeout(ctx, p.timeout)
	defer cancel()

	//nolint:gosec // fixed binary and arguments; the path is absolute and checked by the caller
	cmd := exec.CommandContext(ctx, p.path,
		"-v", "error",
		"-print_format", "json",
		"-show_format", "-show_streams", "-show_chapters",
		"-i", path,
	)
	// A process stuck reading a dead network share may ignore the kill;
	// do not wait for it for ever.
	cmd.WaitDelay = 5 * time.Second
	out, err := cmd.Output()
	if err != nil {
		if ctx.Err() != nil {
			if errors.Is(ctx.Err(), context.DeadlineExceeded) {
				return Result{}, nil, fmt.Errorf("ffprobe did not finish within %s", p.timeout)
			}
			return Result{}, nil, ctx.Err()
		}
		var exitErr *exec.ExitError
		if errors.As(err, &exitErr) {
			msg := lastLine(string(exitErr.Stderr), path)
			if msg == "" {
				msg = exitErr.Error()
			}
			return Result{}, nil, fmt.Errorf("ffprobe could not read the file: %s", msg)
		}
		return Result{}, nil, fmt.Errorf("running ffprobe: %w", err)
	}
	res, err := Parse(out)
	if err != nil {
		return Result{}, nil, err
	}
	return res, out, nil
}

// lastLine returns ffprobe's verdict: the last line it printed, without
// the path it starts with (the caller knows it). Earlier lines are
// decoder chatter.
func lastLine(stderr, path string) string {
	lines := strings.Split(strings.TrimSpace(stderr), "\n")
	msg := strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(lines[len(lines)-1]), path+":"))
	if len(msg) > 300 {
		msg = msg[:300]
	}
	return msg
}

type rawOutput struct {
	Format struct {
		FormatName string `json:"format_name"`
		Duration   string `json:"duration"`
		BitRate    string `json:"bit_rate"`
	} `json:"format"`
	Chapters []json.RawMessage `json:"chapters"`
	Streams  []rawStream       `json:"streams"`
}

type rawStream struct {
	Index            int               `json:"index"`
	CodecType        string            `json:"codec_type"`
	CodecName        string            `json:"codec_name"`
	Profile          string            `json:"profile"`
	Width            int               `json:"width"`
	Height           int               `json:"height"`
	PixFmt           string            `json:"pix_fmt"`
	ColorTransfer    string            `json:"color_transfer"`
	BitsPerRawSample string            `json:"bits_per_raw_sample"`
	AvgFrameRate     string            `json:"avg_frame_rate"`
	RFrameRate       string            `json:"r_frame_rate"`
	Channels         int               `json:"channels"`
	ChannelLayout    string            `json:"channel_layout"`
	BitRate          string            `json:"bit_rate"`
	Tags             map[string]string `json:"tags"`
	Disposition      map[string]int    `json:"disposition"`
	SideData         []struct {
		Type      string `json:"side_data_type"`
		DVProfile int    `json:"dv_profile"`
	} `json:"side_data_list"`
}

// tag finds a tag whatever its case; Matroska writes "BPS", MP4 "language".
func (s rawStream) tag(name string) string {
	for k, v := range s.Tags {
		if strings.EqualFold(k, name) {
			return v
		}
	}
	return ""
}

// imageSubtitles are picture-based subtitle formats.
var imageSubtitles = map[string]bool{
	"hdmv_pgs_subtitle": true, "dvd_subtitle": true, "dvb_subtitle": true, "xsub": true,
}

// Parse turns ffprobe's JSON (-show_format -show_streams -show_chapters)
// into a Result.
func Parse(out []byte) (Result, error) {
	var raw rawOutput
	if err := json.Unmarshal(out, &raw); err != nil {
		return Result{}, fmt.Errorf("unexpected ffprobe output: %w", err)
	}
	res := Result{
		Container: container(raw.Format.FormatName),
		Bitrate:   atoi(raw.Format.BitRate),
		Chapters:  len(raw.Chapters),
	}
	if d, err := strconv.ParseFloat(raw.Format.Duration, 64); err == nil && d > 0 {
		res.DurationMs = int64(math.Round(d * 1000))
	}
	for _, s := range raw.Streams {
		// Cover art is stored as a video track; it is not one.
		if s.Disposition["attached_pic"] == 1 {
			continue
		}
		st := Stream{
			Index: s.Index, Kind: s.CodecType, Codec: s.CodecName, Profile: s.Profile,
			Title:           s.tag("title"),
			Default:         s.Disposition["default"] == 1,
			Forced:          s.Disposition["forced"] == 1,
			HearingImpaired: s.Disposition["hearing_impaired"] == 1,
			Commentary:      s.Disposition["comment"] == 1,
			Bitrate:         atoi(s.BitRate),
		}
		if st.Bitrate == 0 {
			// Matroska keeps per-track statistics in tags.
			st.Bitrate = atoi(s.tag("BPS"))
		}
		if lang := strings.ToLower(strings.TrimSpace(s.tag("language"))); lang != "und" {
			st.Language = lang
		}
		// Many files say these only in the track title.
		title := strings.ToLower(st.Title)
		st.Forced = st.Forced || strings.Contains(title, "forced")
		st.HearingImpaired = st.HearingImpaired || strings.Contains(title, "sdh") || strings.Contains(title, "hearing impaired")
		st.Commentary = st.Commentary || strings.Contains(title, "commentary")

		switch s.CodecType {
		case KindVideo:
			st.Width, st.Height = s.Width, s.Height
			st.FPS = rate(s.AvgFrameRate)
			if st.FPS == 0 {
				st.FPS = rate(s.RFrameRate)
			}
			st.BitDepth = bitDepth(s.BitsPerRawSample, s.PixFmt)
			switch s.ColorTransfer {
			case "smpte2084":
				st.HDR = HDR10
			case "arib-std-b67":
				st.HDR = HDRHLG
			}
			for _, sd := range s.SideData {
				if strings.HasPrefix(sd.Type, "DOVI") {
					st.HDR, st.DVProfile = HDRDolbyVision, sd.DVProfile
				}
			}
		case KindAudio:
			st.Channels, st.ChannelLayout = s.Channels, s.ChannelLayout
			st.Atmos = strings.Contains(s.Profile, "Atmos")
		case KindSubtitle:
			st.Text = !imageSubtitles[s.CodecName]
		default:
			// Attachments (fonts) and data tracks are not listed.
			continue
		}
		res.Streams = append(res.Streams, st)
	}
	return res, nil
}

func container(formatName string) string {
	switch {
	case strings.Contains(formatName, "matroska"):
		return "mkv"
	case strings.Contains(formatName, "mp4"):
		return "mp4"
	case formatName == "mpegts":
		return "ts"
	case formatName == "mpeg":
		return "mpg"
	case formatName == "asf":
		return "wmv"
	}
	name, _, _ := strings.Cut(formatName, ",")
	return name
}

func atoi(s string) int64 {
	n, err := strconv.ParseInt(strings.TrimSpace(s), 10, 64)
	if err != nil || n < 0 {
		return 0
	}
	return n
}

// rate parses "24000/1001" to frames per second, to three decimals.
func rate(s string) float64 {
	num, den, ok := strings.Cut(s, "/")
	n, err1 := strconv.ParseFloat(num, 64)
	d := 1.0
	var err2 error
	if ok {
		d, err2 = strconv.ParseFloat(den, 64)
	}
	if err1 != nil || err2 != nil || n <= 0 || d <= 0 {
		return 0
	}
	return math.Round(n/d*1000) / 1000
}

func bitDepth(raw, pixFmt string) int {
	if n := atoi(raw); n > 0 {
		return int(n)
	}
	switch {
	case pixFmt == "":
		return 0
	case strings.Contains(pixFmt, "p12"):
		return 12
	case strings.Contains(pixFmt, "p10"):
		return 10
	default:
		return 8
	}
}
