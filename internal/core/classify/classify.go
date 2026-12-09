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
		for _, part := range strings.Split(dir, string(filepath.Separator)) {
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
	if isWord(lower, "sample") {
		return Sample
	}
	if isWord(lower, "trailer") {
		return Extra
	}
	return Video
}

// isWord reports whether word appears in s as a whole word, so "sample"
// matches "movie.sample" and "sample-movie" but not "Resampled".
func isWord(s, word string) bool {
	for i := 0; ; {
		j := strings.Index(s[i:], word)
		if j < 0 {
			return false
		}
		start, end := i+j, i+j+len(word)
		if (start == 0 || !isAlnum(s[start-1])) && (end == len(s) || !isAlnum(s[end])) {
			return true
		}
		i = end
	}
}

func isAlnum(b byte) bool {
	return b >= 'a' && b <= 'z' || b >= '0' && b <= '9'
}

// SkipDir reports whether a folder is left out of a scan altogether:
// hidden folders and the system folders of NAS boxes and Windows shares.
func SkipDir(name string) bool {
	if name == "" {
		return false
	}
	if name[0] == '.' || name[0] == '#' {
		return true
	}
	switch strings.ToLower(name) {
	case "@eadir", "$recycle.bin", "lost+found", "system volume information":
		return true
	}
	return false
}
