// Package classify sorts the files of a media library into kinds by name
// alone, without opening them.
package classify

import (
	"path/filepath"
	"strings"
)

// File classes, also the values of files.class in the database.
const (
	Video    = "video"
	Sample   = "sample"
	Extra    = "extra"
	Subtitle = "subtitle"
	Image    = "image"
	Metadata = "metadata"
	Other    = "other"
)

// The video list is the union of what Pilot and Prism treat as media.
var byExt = map[string]string{
	".mkv": Video, ".mp4": Video, ".avi": Video, ".mov": Video, ".wmv": Video, ".m4v": Video,
	".ts": Video, ".m2ts": Video, ".webm": Video, ".mpg": Video, ".mpeg": Video, ".flv": Video,

	".srt": Subtitle, ".ass": Subtitle, ".ssa": Subtitle, ".sub": Subtitle, ".idx": Subtitle,
	".vtt": Subtitle, ".sup": Subtitle, ".smi": Subtitle,

	".jpg": Image, ".jpeg": Image, ".png": Image, ".webp": Image, ".gif": Image, ".tbn": Image,

	".nfo": Metadata, ".xml": Metadata,
}

// extraFolders are folder names that hold bonus material, not the title.
var extraFolders = map[string]bool{
	"extras": true, "featurettes": true, "trailers": true, "behind the scenes": true,
	"deleted scenes": true, "interviews": true, "shorts": true, "other": true,
}

var sampleFolders = map[string]bool{"sample": true, "samples": true}

// Ext returns the lower-case extension of a file name, with its dot.
func Ext(name string) string {
	return strings.ToLower(filepath.Ext(name))
}

// Class returns the class of the file at relPath, its path below the
// library folder. Only a video can be a sample or an extra.
//
// The rules are narrow on purpose, because a title can carry these very
// words: the series "Extras" and "Trailer Park Boys", the film "The
// Sample". A folder directly in the library is a title's own folder and
// never marks its contents as extras; "trailer" counts only at the end of
// a file name ("Movie-trailer.mkv") and "sample" only at its start or end.
func Class(relPath string) string {
	name := filepath.Base(relPath)
	class, ok := byExt[Ext(name)]
	if !ok {
		return Other
	}
	if class != Video {
		return class
	}
	dir := filepath.Dir(relPath)
	if dir != "." {
		parts := strings.Split(dir, string(filepath.Separator))
		for _, part := range parts[1:] {
			p := strings.ToLower(part)
			if sampleFolders[p] {
				return Sample
			}
			if extraFolders[p] {
				return Extra
			}
		}
	}
	lower := strings.ToLower(strings.TrimSuffix(name, filepath.Ext(name)))
	if endsWithWord(lower, "sample") || startsWithWord(lower, "sample") {
		return Sample
	}
	if endsWithWord(lower, "trailer") {
		return Extra
	}
	return Video
}

// endsWithWord reports whether s ends with word as a whole word, so
// "sample" matches "movie.sample" and "sample" but not "resample".
func endsWithWord(s, word string) bool {
	if !strings.HasSuffix(s, word) {
		return false
	}
	start := len(s) - len(word)
	return start == 0 || !isAlnum(s[start-1])
}

// startsWithWord is endsWithWord for the start: "sample-movie", not
// "sampled".
func startsWithWord(s, word string) bool {
	return strings.HasPrefix(s, word) && (len(s) == len(word) || !isAlnum(s[len(word)]))
}

func isAlnum(b byte) bool {
	return b >= 'a' && b <= 'z' || b >= '0' && b <= '9'
}

// discFolders are the folders of a Blu-ray or DVD copied whole. Atlas
// leaves disc copies out: their hundreds of small stream and playlist
// files are not titles and would swamp the list.
var discFolders = map[string]bool{"bdmv": true, "certificate": true, "video_ts": true, "audio_ts": true}

// discImages are whole-disc image files, left out for the same reason.
var discImages = map[string]bool{".iso": true, ".img": true}

// SkipDir reports whether a folder is left out of a scan altogether:
// hidden folders, the system folders of NAS boxes and Windows shares, and
// the folders of a copied disc.
func SkipDir(name string) bool {
	if name == "" {
		return false
	}
	if name[0] == '.' || name[0] == '#' {
		return true
	}
	lower := strings.ToLower(name)
	switch lower {
	case "@eadir", "$recycle.bin", "lost+found", "system volume information":
		return true
	}
	return discFolders[lower]
}

// SkipFile reports whether a file is left out of a scan by its name.
func SkipFile(name string) bool {
	return discImages[Ext(name)]
}

// Skipped reports whether the file at relPath, its path below the library
// folder, is one a scan leaves out. The scan uses it to tell a file it
// stopped recording from a file that disappeared.
func Skipped(relPath string) bool {
	parts := strings.Split(filepath.ToSlash(relPath), "/")
	for _, dir := range parts[:len(parts)-1] {
		if SkipDir(dir) {
			return true
		}
	}
	return SkipFile(parts[len(parts)-1])
}

// Kinds of clutter a release leaves beside a title, as JunkKind names
// them.
const (
	JunkText    = "text"    // release notes, checksums, links
	JunkSample  = "sample"  // sample clips
	JunkArchive = "archive" // the packed copy, or part of one
	JunkImage   = "image"   // screenshots and artwork
)

var junkText = map[string]bool{
	".txt": true, ".nfo": true, ".sfv": true, ".torrent": true, ".website": true, ".url": true,
	".exe": true, ".ds_store": true, ".diz": true, ".md5": true,
}

var junkArchive = map[string]bool{".rar": true, ".part": true, ".zip": true, ".7z": true, ".par2": true}

// JunkKind says what kind of clutter a file of the given class is, or
// "" when it is not clutter. A subtitle, an extra, a video and a file
// of a kind not listed here are never clutter: a clean-up offers only
// what this names.
func JunkKind(relPath, class string) string {
	ext := Ext(filepath.Base(relPath))
	switch class {
	case Sample:
		return JunkSample
	case Image:
		return JunkImage
	case Metadata, Other:
	default:
		return ""
	}
	switch {
	case junkText[ext]:
		return JunkText
	case junkArchive[ext], isRarPart(ext):
		return JunkArchive
	}
	return ""
}

// isRarPart reports whether ext is a part of a split archive: ".r00"
// to ".r999".
func isRarPart(ext string) bool {
	if len(ext) < 4 || len(ext) > 5 || ext[1] != 'r' {
		return false
	}
	for _, c := range ext[2:] {
		if c < '0' || c > '9' {
			return false
		}
	}
	return true
}
