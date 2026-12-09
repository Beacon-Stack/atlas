package pathguard

import "testing"

func TestInside(t *testing.T) {
	dirs := []string{"/data/tv", "/data/movies/"}
	cases := []struct {
		path string
		want bool
	}{
		{"/data/tv", true},
		{"/data/tv/Show/S01/e1.mkv", true},
		{"/data/movies", true},
		{"/data/movies/A (2020)/a.mkv", true},
		// Sharing a prefix is not being inside.
		{"/data/tv-old/x.mkv", false},
		{"/data", false},
		{"/data/torrents/tv/x.mkv", false},
		// ".." is resolved before comparing.
		{"/data/tv/../torrents/x.mkv", false},
		{"/data/tv/Show/../Other/e.mkv", true},
		{"data/tv/x.mkv", false},
		{"", false},
	}
	for _, c := range cases {
		if got := Inside(c.path, dirs); got != c.want {
			t.Errorf("Inside(%q) = %v; want %v", c.path, got, c.want)
		}
	}
	if Inside("/data/tv/x", nil) {
		t.Error("no folders must contain nothing")
	}
}
