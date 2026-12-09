package nameparse

import "testing"

func ip(n int) *int { return &n }

// Names taken from a real library.
func TestParse(t *testing.T) {
	cases := []struct {
		path string
		want Parsed
	}{
		{"Fight Club (1999) BDRemux 1080p [2xUKR_ENG] [Hurtom].mkv", Parsed{Title: "Fight Club", Year: 1999}},
		{"Saving Private Ryan 1998.1080p.BluRay.x264 . NVEE/Saving Private Ryan 1998.1080p.BluRay.x264 . NVEE.mp4", Parsed{Title: "Saving Private Ryan", Year: 1998}},
		{"Annihilation (2018) [WEBRip] [720p] [YTS.AM]/Annihilation.2018.720p.WEBRip.x264-[YTS.AM].mp4", Parsed{Title: "Annihilation", Year: 2018}},
		{"Box of Moonlight [1996] Tom DiCillo.avi", Parsed{Title: "Box of Moonlight", Year: 1996}},
		// "Part 2" before the year belongs to the title.
		{"The Godfather Part 2 (1974) [1080p]/The.Godfather.Part.2.1974.1080p.BrRip.x264.BOKUTOX.YIFY.mp4", Parsed{Title: "The Godfather Part 2", Year: 1974}},
		{"John.Wick.Chapter.2.2017.1080p.WEB-DL.H264.AC3-EVO/John.Wick.Chapter.2.2017.1080p.WEB-DL.H264.AC3-EVO.mkv", Parsed{Title: "John Wick Chapter 2", Year: 2017}},
		// A film split over two files: same title, different parts.
		{"Coen Brothers Filmography/Blood Simple [1984]/Blood Simple [1984] [Cd1].avi", Parsed{Title: "Blood Simple", Year: 1984, Part: 1}},
		{"Coen Brothers Filmography/Blood Simple [1984]/Blood Simple [1984] [Cd2].avi", Parsed{Title: "Blood Simple", Year: 1984, Part: 2}},
		{"Step Brothers (2008)/Step.Brothers.2008.UNRATED.BRRip.720p.YIFY.mkv", Parsed{Title: "Step Brothers", Year: 2008, Edition: "Unrated"}},
		{"Edge of Tomorrow (2014) x 1600 (2160p) HDR 5.1 x265 10bit Phun Psyz.mkv", Parsed{Title: "Edge of Tomorrow", Year: 2014}},
		{"Blade Runner 2049 (2017)/Blade.Runner.2049.2017.2160p.mkv", Parsed{Title: "Blade Runner 2049", Year: 2017}},
		{"1917 (2019)/1917.2019.1080p.mkv", Parsed{Title: "1917", Year: 2019}},
		// The file name has no year; the folder does.
		{"Heat (1995)/heat-1080p.mkv", Parsed{Title: "Heat", Year: 1995}},
		{"Heat (1995)/heat.extended.cd2.mkv", Parsed{Title: "Heat", Year: 1995, Edition: "Extended", Part: 2}},
		// Episodes.
		{"Killjoys (2015) Season 4 S04 (1080p BluRay x265)/Killjoys.S04E07.O.Mother,.Where.Art.Thou.1080p.10bit.BluRay.mkv", Parsed{Title: "Killjoys", Year: 2015, Season: ip(4), Episode: ip(7)}},
		{"How the Universe Works Season 6/How the Universe Works S06E05 Uranus & Neptune (1080p x265).mkv", Parsed{Title: "How the Universe Works", Season: ip(6), Episode: ip(5)}},
		// The series' year comes from its folder when the name lacks it.
		{"Andor (2022)/Season 01/Andor - S01E01 - Kassa.mkv", Parsed{Title: "Andor", Year: 2022, Season: ip(1), Episode: ip(1)}},
		{"Doctor Who (1963)/Season 01/Doctor.Who.S01E01.mkv", Parsed{Title: "Doctor Who", Year: 1963, Season: ip(1), Episode: ip(1)}},
		// A folder named after something else gives no year.
		{"Recorded 2019/Andor - S01E01.mkv", Parsed{Title: "Andor", Season: ip(1), Episode: ip(1)}},
		{"Doctor Who (2005)/Doctor Who (2005) - s02e03.mkv", Parsed{Title: "Doctor Who", Year: 2005, Season: ip(2), Episode: ip(3)}},
		// Nothing to go on.
		{"New England Patriots Collection/Super Bowl XXXIX-Eagles.mp4", Parsed{Title: "Super Bowl XXXIX-Eagles"}},
	}
	for _, c := range cases {
		got := Parse(c.path)
		if got.Title != c.want.Title || got.Year != c.want.Year || got.Part != c.want.Part || got.Edition != c.want.Edition ||
			!same(got.Season, c.want.Season) || !same(got.Episode, c.want.Episode) {
			t.Errorf("Parse(%q)\n  got  %s\n  want %s", c.path, show(got), show(c.want))
		}
	}
}

func same(a, b *int) bool {
	if a == nil || b == nil {
		return a == b
	}
	return *a == *b
}

func show(p Parsed) string {
	s := "title=" + p.Title + " year=" + itoa(p.Year) + " part=" + itoa(p.Part) + " edition=" + p.Edition
	if p.Season != nil {
		s += " s=" + itoa(*p.Season)
	}
	if p.Episode != nil {
		s += " e=" + itoa(*p.Episode)
	}
	return s
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	out := ""
	for n > 0 {
		out = string(rune('0'+n%10)) + out
		n /= 10
	}
	return out
}

func TestKey(t *testing.T) {
	key := func(path string) string {
		p := Parse(path)
		return Key(p.Title, p.Year, p.Season, p.Episode, p.Edition, p.Part)
	}
	// Two releases of one film are one title.
	a := key("Glass (2019) [BluRay] [1080p] [YTS.AM]/Glass.2019.1080p.BluRay.x264-[YTS.AM].mp4")
	b := key("Glass.2019.1080p.WEB-DL.DD5.1.H264-CMRG[EtHD]/Glass.2019.1080p.WEB-DL.DD5.1.H264-CMRG[EtHD].mkv")
	if a == "" || a != b {
		t.Errorf("two releases of Glass: %q and %q", a, b)
	}
	// Punctuation and case do not make a different title.
	if Key("Hail, Caesar!", 2016, nil, nil, "", 0) != Key("hail caesar", 2016, nil, nil, "", 0) {
		t.Error("punctuation made a different title")
	}
	// The parts of one film, a remake, and another cut are not duplicates.
	distinct := []string{
		key("Blood Simple [1984]/Blood Simple [1984] [Cd1].avi"),
		key("Blood Simple [1984]/Blood Simple [1984] [Cd2].avi"),
		key("The Thing (1982)/The Thing (1982).mkv"),
		key("The Thing (2011)/The Thing (2011).mkv"),
		key("Step Brothers (2008)/Step.Brothers.2008.UNRATED.720p.mkv"),
		key("Step Brothers (2008)/Step.Brothers.2008.720p.mkv"),
		key("Show/Show.S01E01.mkv"),
		key("Show/Show.S01E02.mkv"),
	}
	seen := map[string]bool{}
	for _, k := range distinct {
		if k == "" || seen[k] {
			t.Errorf("key %q is empty or repeated in %v", k, distinct)
		}
		seen[k] = true
	}
	// Not enough to go on: no key, so never grouped.
	if k := key("New England Patriots Collection/Super Bowl XXXIX-Eagles.mp4"); k != "" {
		t.Errorf("a movie without a year got key %q", k)
	}
	if k := Key("", 2000, nil, nil, "", 0); k != "" {
		t.Errorf("no title got key %q", k)
	}
}
