package classify

import "testing"

func TestClass(t *testing.T) {
	cases := map[string]string{
		"Andor (2022)/Season 01/Andor S01E01.mkv": Video,
		"Movie (2020)/Movie.2020.1080p.MP4":       Video,
		"Movie (2020)/Movie.en.srt":               Subtitle,
		"Movie (2020)/poster.JPG":                 Image,
		"Movie (2020)/movie.nfo":                  Metadata,
		"Movie (2020)/RARBG.txt":                  Other,
		"Movie (2020)/noext":                      Other,
		"Movie (2020)/Sample/movie.mkv":           Sample,
		"Movie (2020)/movie-sample.mkv":           Sample,
		"Movie (2020)/movie.sample.mkv":           Sample,
		"Movie (2020)/Extras/Making Of.mkv":       Extra,
		"Movie (2020)/Behind The Scenes/x.mp4":    Extra,
		"Movie (2020)/Movie-trailer.mp4":          Extra,
		// A word inside another word is not a match.
		"Resampled (2019)/Resampled.2019.mkv":       Video,
		"The Trailers Park (2001)/Trailerspark.mkv": Video,
		// Only videos become samples or extras.
		"Movie (2020)/Extras/notes.nfo": Metadata,
		"top-level.mkv":                 Video,
	}
	for path, want := range cases {
		if got := Class(path); got != want {
			t.Errorf("Class(%q) = %q; want %q", path, got, want)
		}
	}
}

func TestSkipDir(t *testing.T) {
	for _, name := range []string{".git", "#recycle", "#snapshot", "@eaDir", "$RECYCLE.BIN", "lost+found"} {
		if !SkipDir(name) {
			t.Errorf("SkipDir(%q) = false; want true", name)
		}
	}
	for _, name := range []string{"Andor (2022)", "Season 01", "_unsorted", "Extras", "@home"} {
		if SkipDir(name) {
			t.Errorf("SkipDir(%q) = true; want false", name)
		}
	}
}
