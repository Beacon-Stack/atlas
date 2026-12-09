// Package nameparse reads a title out of a media file's name: the movie
// and its year, or the series, season and episode. Atlas uses it for
// files no app tracks, to tell which files are the same title.
//
// The patterns follow Prism's and Pilot's parsers. It is lenient: what it
// cannot work out is left empty, and a file without a usable title gets
// no key and is never grouped with anything.
package nameparse

import (
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"unicode"
)

// Parsed is what a file name says.
type Parsed struct {
	Title string
	Year  int
	// Season and Episode are set for an episode ("S01E02").
	Season, Episode *int
	// Edition is a named cut: "Extended", "Director's Cut".
	Edition string
	// Part is the number of a film split over several files ("CD2").
	// 0 for a film in one file.
	Part int
}

// stopTokens mark where a title ends and release details begin.
var stopTokens = []string{
	"2160p", "1080p", "1080i", "720p", "720i", "576p", "480p", "4k", "uhd",
	"bluray", "blu-ray", "bdrip", "brrip", "bdremux", "dvdrip", "dvdscr", "dvd",
	"webrip", "web-rip", "web-dl", "webdl", "web", "hdtv", "hdcam", "cam",
	"hdrip", "vhsrip", "r5",
	"x264", "x265", "h264", "h265", "hevc", "avc", "xvid", "divx",
	"10bit", "10-bit", "hdr", "hdr10", "dolbyvision",
	"dts", "dts-hd", "dtshd", "truehd", "atmos", "ddp", "ac3", "aac", "flac", "eac3",
	"repack", "proper", "extended", "theatrical", "unrated", "retail", "limited",
	"remux", "imax", "hybrid", "remastered",
}

var (
	stopRe = func() *regexp.Regexp {
		escaped := make([]string, len(stopTokens))
		for i, t := range stopTokens {
			escaped[i] = regexp.QuoteMeta(t)
		}
		return regexp.MustCompile(`(?i)\b(?:` + strings.Join(escaped, "|") + `)\b`)
	}()
	yearRe    = regexp.MustCompile(`\b((?:19|20)\d{2})\b`)
	episodeRe = regexp.MustCompile(`(?i)(?:^|[\s._\-\[(])S(\d{1,2})[\s._-]?E(\d{1,3})`)
	// partRe is looked for only after the year, so that "The Godfather
	// Part 2 (1974)" keeps its title and "Blood Simple [1984] [Cd2]" is
	// part 2 of a film.
	discRe = regexp.MustCompile(`(?i)\b(?:cd|disc|disk)[\s._-]?(\d{1,2})\b`)
	partRe = regexp.MustCompile(`(?i)\b(?:cd|disc|disk|part|pt)[\s._-]?(\d{1,2})\b`)
)

type editionRule struct {
	name string
	re   *regexp.Regexp
}

// Specific patterns before broad ones.
var editionRules = []editionRule{
	{"Director's Cut", regexp.MustCompile(`(?i)\bdirector'?s[\s._-]?(?:cut|edition)\b`)},
	{"Extended", regexp.MustCompile(`(?i)\bextended\b`)},
	{"Theatrical", regexp.MustCompile(`(?i)\btheatrical\b`)},
	{"Unrated", regexp.MustCompile(`(?i)\b(?:unrated|uncensored)\b`)},
	{"Ultimate", regexp.MustCompile(`(?i)\bultimate[\s._-]?(?:cut|edition)\b`)},
	{"Special Edition", regexp.MustCompile(`(?i)\bspecial[\s._-]?edition\b`)},
	{"IMAX", regexp.MustCompile(`(?i)\bimax\b`)},
	{"Final Cut", regexp.MustCompile(`(?i)\bfinal[\s._-]?cut\b`)},
	{"Open Matte", regexp.MustCompile(`(?i)\bopen[\s._-]?matte\b`)},
	{"Redux", regexp.MustCompile(`(?i)\bredux\b`)},
}

var videoExts = map[string]bool{
	".mkv": true, ".mp4": true, ".avi": true, ".mov": true, ".wmv": true, ".m4v": true,
	".ts": true, ".m2ts": true, ".flv": true, ".webm": true, ".mpg": true, ".mpeg": true,
}

// Parse reads the file at relPath, its path below the library folder.
// The file's own name is tried first; when it does not give a movie's
// year, the folder it sits in is tried.
func Parse(relPath string) Parsed {
	relPath = filepath.ToSlash(relPath)
	name := relPath
	folder := ""
	if i := strings.LastIndex(relPath, "/"); i >= 0 {
		name = relPath[i+1:]
		folder = relPath[:i]
		if j := strings.LastIndex(folder, "/"); j >= 0 {
			folder = folder[j+1:]
		}
	}
	if ext := strings.ToLower(filepath.Ext(name)); videoExts[ext] {
		name = name[:len(name)-len(ext)]
	}

	if p, ok := parseEpisode(name); ok {
		if p.Title == "" && folder != "" {
			// "S01E02.mkv" inside "Show Name/Season 1": no title to be had
			// from one folder up either, so leave it empty.
			if fp, ok := parseEpisode(folder); ok {
				p.Title = fp.Title
			}
		}
		if p.Year == 0 && p.Title != "" {
			p.Year = seriesYear(relPath, p.Title)
		}
		return p
	}

	p := parseMovie(name)
	if (p.Year == 0 || p.Title == "") && folder != "" {
		if fp := parseMovie(folder); fp.Year != 0 && fp.Title != "" {
			fp.Part = p.Part
			if fp.Edition == "" {
				fp.Edition = p.Edition
			}
			return fp
		}
	}
	return p
}

// seriesYear looks for the series' year in the folders above an episode:
// "Doctor Who (2005)/Season 01/Doctor.Who.S01E01.mkv" is from 2005. The
// year tells remakes with one name apart. Only a folder named after the
// same title counts, nearest first; 0 when none gives a year.
func seriesYear(relPath, title string) int {
	parts := strings.Split(relPath, "/")
	want := normalize(title)
	for i := len(parts) - 2; i >= 0; i-- {
		if fp := parseMovie(parts[i]); fp.Year != 0 && normalize(fp.Title) == want {
			return fp.Year
		}
	}
	return 0
}

func parseEpisode(name string) (Parsed, bool) {
	m := episodeRe.FindStringSubmatchIndex(name)
	if m == nil {
		return Parsed{}, false
	}
	season, _ := strconv.Atoi(name[m[2]:m[3]])
	episode, _ := strconv.Atoi(name[m[4]:m[5]])
	head := spaced(name[:m[0]])
	p := Parsed{Season: &season, Episode: &episode}
	// "Killjoys (2015) Season 4 " -> the year is kept apart, and words
	// after it are not part of the title.
	if ym := lastYear(head, len(head)); ym != nil && ym[0] > 0 {
		p.Year, _ = strconv.Atoi(head[ym[0]:ym[1]])
		head = head[:ym[0]]
	}
	p.Title = clean(head)
	return p, true
}

func parseMovie(name string) Parsed {
	s := spaced(name)
	stop := len(s)
	if m := stopRe.FindStringIndex(s); m != nil {
		stop = m[0]
	}
	var p Parsed
	cut := stop
	if ym := lastYear(s, stop); ym != nil {
		// A title that is only a year ("1917 2019") keeps it as its title.
		if strings.TrimSpace(s[:ym[0]]) != "" {
			p.Year, _ = strconv.Atoi(s[ym[0]:ym[1]])
			cut = ym[0]
		}
	}
	p.Title = clean(s[:cut])
	tail := s[cut:]
	if p.Year != 0 {
		if m := partRe.FindStringSubmatch(tail); m != nil {
			p.Part, _ = strconv.Atoi(m[1])
		}
	} else if m := discRe.FindStringSubmatch(s); m != nil {
		// Without a year there is no telling where the title ends, so only
		// the unambiguous markers count ("heat.cd2", not "Part 2").
		p.Part, _ = strconv.Atoi(m[1])
	}
	for _, r := range editionRules {
		if r.re.MatchString(tail) {
			p.Edition = r.name
			break
		}
	}
	return p
}

// lastYear returns the position of the last year that starts before
// limit, or nil.
func lastYear(s string, limit int) []int {
	var last []int
	for _, m := range yearRe.FindAllStringIndex(s, -1) {
		if m[0] > limit {
			break
		}
		last = m
	}
	return last
}

// spaced turns separators and brackets into single spaces.
func spaced(s string) string {
	s = strings.Map(func(r rune) rune {
		switch r {
		case '.', '_', '[', ']', '(', ')', '{', '}':
			return ' '
		}
		return r
	}, s)
	return strings.Join(strings.Fields(s), " ")
}

func clean(s string) string {
	return strings.TrimSpace(strings.Trim(strings.TrimSpace(s), "-–"))
}

// Key identifies a title for grouping: files with the same key are the
// same movie cut and part, or the same episode. An episode's key leaves
// the year out, because many file names do not give it; the duplicates
// report tells remakes apart by the year where it is known. It is empty when there is
// not enough to go on (a movie without a year, anything without a title),
// and such a file is grouped with nothing.
func Key(title string, year int, season, episode *int, edition string, part int) string {
	t := normalize(title)
	if t == "" {
		return ""
	}
	if season != nil && episode != nil {
		return "e|" + t + "|s" + strconv.Itoa(*season) + "e" + strconv.Itoa(*episode)
	}
	if year == 0 {
		return ""
	}
	key := "m|" + t + "|" + strconv.Itoa(year)
	if edition != "" {
		key += "|" + normalize(edition)
	}
	if part > 0 {
		key += "|p" + strconv.Itoa(part)
	}
	return key
}

// normalize reduces a title to its letters and digits in lower case, so
// "Hail, Caesar!" and "Hail Caesar" are one title.
func normalize(s string) string {
	s = strings.ReplaceAll(strings.ToLower(s), "&", "and")
	var b strings.Builder
	for _, r := range s {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			b.WriteRune(r)
		}
	}
	return b.String()
}
