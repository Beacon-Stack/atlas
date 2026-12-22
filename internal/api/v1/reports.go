package v1

import (
	"context"
	"database/sql"
	"net/http"

	"github.com/danielgtaylor/huma/v2"

	"github.com/beacon-stack/atlas/internal/core/reports"
)

type spaceSliceBody struct {
	Value string `json:"value" doc:"As stored (2160p, hevc). Empty when not known: the video has not been read, or could not be"`
	Files int64  `json:"files"`
	Bytes int64  `json:"bytes"`
}

type spaceAudioBody struct {
	Codec   string `json:"codec" doc:"As ffprobe names it. Empty when not known"`
	Profile string `json:"profile,omitempty" doc:"For DTS only: which DTS it is"`
	Atmos   bool   `json:"atmos"`
	Files   int64  `json:"files"`
	Bytes   int64  `json:"bytes"`
}

type spaceFolderBody struct {
	LibraryID string `json:"library_id"`
	Name      string `json:"name"`
	Files     int64  `json:"files"`
	Bytes     int64  `json:"bytes"`
}

type spaceReportInput struct {
	LibraryID string `query:"library_id" doc:"Only files of this library"`
}

type spaceReportOutput struct {
	Body struct {
		Files      int64 `json:"files"`
		Bytes      int64 `json:"bytes"`
		OtherNames int64 `json:"other_names" doc:"Names left out because they are another name (a hard link) of a file already counted"`

		Libraries []spaceSliceBody `json:"libraries" doc:"Every video file, by library id"`
		Classes   []spaceSliceBody `json:"classes" doc:"Every video file, by class: video, sample or extra"`

		Owners      []spaceSliceBody  `json:"owners" doc:"Videos, by whether the owning app tracks them: tracked, untracked, or empty when not compared yet"`
		Resolutions []spaceSliceBody  `json:"resolutions" doc:"Videos"`
		VideoCodecs []spaceSliceBody  `json:"video_codecs" doc:"Videos"`
		HDR         []spaceSliceBody  `json:"hdr" doc:"Videos. sdr: read and found to have no HDR"`
		Containers  []spaceSliceBody  `json:"containers" doc:"Videos"`
		Audio       []spaceAudioBody  `json:"audio" doc:"Videos, by the format of the main audio track"`
		Folders     []spaceFolderBody `json:"folders" doc:"The largest folders directly inside a library"`
	}
}

func toSpaceSlices(in []reports.Slice) []spaceSliceBody {
	out := make([]spaceSliceBody, 0, len(in))
	for _, s := range in {
		out = append(out, spaceSliceBody{Value: s.Value, Files: s.Files, Bytes: s.Bytes})
	}
	return out
}

// RegisterReportsRoutes registers the reports. They read the database
// only.
func RegisterReportsRoutes(api huma.API, db *sql.DB) {
	huma.Register(api, huma.Operation{
		OperationID: "space-report",
		Method:      http.MethodGet,
		Path:        "/api/v1/reports/space",
		Summary:     "Say where the disk space goes",
		Description: "Files and bytes by library, class, resolution, codec, HDR kind, container and audio format, and the largest folders. Every list is ordered largest first. Only video files are counted (samples and extras included): subtitles, images and other files are not. Files the last scan did not find are left out, and a file with several names (hard links) is counted once.",
		Tags:        []string{"Reports"},
	}, func(ctx context.Context, in *spaceReportInput) (*spaceReportOutput, error) {
		s, err := reports.SpaceReport(ctx, db, in.LibraryID)
		if err != nil {
			return nil, huma.Error500InternalServerError("could not add up the files")
		}
		out := &spaceReportOutput{}
		b := &out.Body
		b.Files, b.Bytes, b.OtherNames = s.Files, s.Bytes, s.OtherNames
		b.Libraries, b.Classes, b.Owners = toSpaceSlices(s.Libraries), toSpaceSlices(s.Classes), toSpaceSlices(s.Owners)
		b.Resolutions, b.VideoCodecs = toSpaceSlices(s.Resolutions), toSpaceSlices(s.VideoCodecs)
		b.HDR, b.Containers = toSpaceSlices(s.HDR), toSpaceSlices(s.Containers)
		b.Audio = make([]spaceAudioBody, 0, len(s.Audio))
		for _, a := range s.Audio {
			b.Audio = append(b.Audio, spaceAudioBody{
				Codec: a.Codec, Profile: a.Profile, Atmos: a.Atmos, Files: a.Files, Bytes: a.Bytes,
			})
		}
		b.Folders = make([]spaceFolderBody, 0, len(s.Folders))
		for _, f := range s.Folders {
			b.Folders = append(b.Folders, spaceFolderBody{LibraryID: f.LibraryID, Name: f.Name, Files: f.Files, Bytes: f.Bytes})
		}
		return out, nil
	})
}
