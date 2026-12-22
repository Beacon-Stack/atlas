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
		// Titles that carry the words themselves.
		"Trailer Park Boys/Season 01/Trailer Park Boys - S01E01 - Pilot.mkv": Video,
		"Extras/Season 01/Extras - S01E01.mkv":                               Video,
		"Other/Some Movie (2020)/Some Movie (2020).mkv":                      Video,
		"The Sample (2019)/The Sample (2019).mkv":                            Video,
		"Extras/Season 01/Extras/Outtakes.mkv":                               Extra,
		"Movie (2020)/sample-movie.mkv":                                      Sample,
		"Movie (2020)/sample.mkv":                                            Sample,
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
	for _, name := range []string{".git", "#recycle", "#snapshot", "@eaDir", "$RECYCLE.BIN", "lost+found", "BDMV", "CERTIFICATE", "VIDEO_TS", "audio_ts"} {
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

func TestSkipped(t *testing.T) {
	skipped := []string{
		"Green.Book.2018.COMPLETE.UHD.BLURAY/BDMV/STREAM/00001.m2ts",
		"Green.Book.2018.COMPLETE.UHD.BLURAY/CERTIFICATE/id.bdmv",
		"LIVE_AID_DISC_1/VIDEO_TS/VTS_01_1.VOB",
		"Old Movie (1999)/Old Movie.ISO",
		"disc.img",
		"#recycle/old.mkv",
	}
	for _, p := range skipped {
		if !Skipped(p) {
			t.Errorf("Skipped(%q) = false; want true", p)
		}
	}
	kept := []string{
		"Green.Book.2018.COMPLETE.UHD.BLURAY/readme.txt",
		"Movie (2020)/Movie.m2ts",
		// A file is judged by its folders and extension, not by its name.
		"Movie (2020)/BDMV.mkv",
		"Certificate (2011)/Certificate.mkv",
	}
	for _, p := range kept {
		if Skipped(p) {
			t.Errorf("Skipped(%q) = true; want false", p)
		}
	}
}

func TestJunkKind(t *testing.T) {
	for rel, want := range map[string]string{
		"Heat/RARBG.txt":         JunkText,
		"Heat/heat.nfo":          JunkText,
		"Heat/.DS_Store":         JunkText,
		"Heat/Sample/sample.mkv": JunkSample,
		"Heat/heat.rar":          JunkArchive,
		"Heat/heat.r07":          JunkArchive,
		"Heat/heat.r123":         JunkArchive,
		"Heat/heat.mkv.part":     JunkArchive,
		"Heat/poster.jpg":        JunkImage,
		// Never clutter.
		"Heat/heat.mkv":            "",
		"Heat/heat.en.srt":         "",
		"Heat/Extras/making.mkv":   "",
		"Heat/movie.xml":           "",
		"Heat/notes.rtf":           "",
		"Heat/heat.rev":            "",
		"Heat/file-without-an-ext": "",
	} {
		if got := JunkKind(rel, Class(rel)); got != want {
			t.Errorf("JunkKind(%q) = %q; want %q", rel, got, want)
		}
	}
}
