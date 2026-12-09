// Package v1 holds the handlers for Atlas's /api/v1 HTTP API.
package v1

import (
	"context"
	"errors"
	"io"
	"net/http"
	"os"
	"time"

	"github.com/danielgtaylor/huma/v2"

	"github.com/beacon-stack/atlas/internal/pulse"
	"github.com/beacon-stack/atlas/internal/version"
)

// SystemInfo is the static and live state the system endpoints report.
type SystemInfo struct {
	StartTime   time.Time
	DBPath      string
	ConfigFile  string
	APIKey      string
	MediaRoots  []string
	FFprobePath string
	// PulseStatus reports the Pulse connection. Nil means standalone.
	PulseStatus func() pulse.Status
}

type mediaRootBody struct {
	Path     string `json:"path" doc:"Folder Atlas may look inside"`
	Exists   bool   `json:"exists" doc:"Whether the folder exists"`
	Readable bool   `json:"readable" doc:"Whether Atlas can list it"`
}

type ffprobeBody struct {
	Available bool   `json:"available" doc:"Whether ffprobe was found; without it, files are listed without stream data"`
	Path      string `json:"path" doc:"Resolved ffprobe path; empty when unavailable"`
}

type systemStatusBody struct {
	AppName       string          `json:"app_name"`
	Version       string          `json:"version"`
	BuildTime     string          `json:"build_time"`
	GoVersion     string          `json:"go_version"`
	StartTime     string          `json:"start_time" doc:"RFC3339 UTC"`
	UptimeSeconds int64           `json:"uptime_seconds"`
	DBPath        string          `json:"db_path"`
	ConfigFile    string          `json:"config_file" doc:"Loaded config file; empty when running on defaults and environment variables"`
	MediaRoots    []mediaRootBody `json:"media_roots"`
	FFprobe       ffprobeBody     `json:"ffprobe"`
	Pulse         pulse.Status    `json:"pulse"`
}

type systemStatusOutput struct {
	Body *systemStatusBody
}

type apiKeyOutput struct {
	Body struct {
		APIKey string `json:"api_key" doc:"Key other services and scripts send as X-Api-Key"`
	}
}

// RegisterSystemRoutes registers the system status and API key endpoints.
func RegisterSystemRoutes(api huma.API, info SystemInfo) {
	huma.Register(api, huma.Operation{
		OperationID: "get-system-status",
		Method:      http.MethodGet,
		Path:        "/api/v1/system/status",
		Summary:     "Get system status",
		Tags:        []string{"System"},
	}, func(_ context.Context, _ *struct{}) (*systemStatusOutput, error) {
		roots := make([]mediaRootBody, 0, len(info.MediaRoots))
		for _, r := range info.MediaRoots {
			roots = append(roots, checkMediaRoot(r))
		}
		status := pulse.Status{State: pulse.StateDisabled}
		if info.PulseStatus != nil {
			status = info.PulseStatus()
		}
		return &systemStatusOutput{Body: &systemStatusBody{
			AppName:       version.DisplayName,
			Version:       version.Version,
			BuildTime:     version.BuildTime,
			GoVersion:     version.GoVersion(),
			StartTime:     info.StartTime.UTC().Format(time.RFC3339),
			UptimeSeconds: int64(time.Since(info.StartTime).Seconds()),
			DBPath:        info.DBPath,
			ConfigFile:    info.ConfigFile,
			MediaRoots:    roots,
			FFprobe:       ffprobeBody{Available: info.FFprobePath != "", Path: info.FFprobePath},
			Pulse:         status,
		}}, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "get-api-key",
		Method:      http.MethodGet,
		Path:        "/api/v1/system/apikey",
		Summary:     "Get the API key",
		Tags:        []string{"System"},
	}, func(_ context.Context, _ *struct{}) (*apiKeyOutput, error) {
		out := &apiKeyOutput{}
		out.Body.APIKey = info.APIKey
		return out, nil
	})
}

// checkMediaRoot reports whether a media root exists and can be listed.
// It never writes: Atlas runs with the library mounted read-only until
// file actions are switched on.
func checkMediaRoot(path string) mediaRootBody {
	out := mediaRootBody{Path: path}
	st, err := os.Stat(path)
	if err != nil || !st.IsDir() {
		return out
	}
	out.Exists = true
	d, err := os.Open(path)
	if err != nil {
		return out
	}
	defer d.Close()
	if _, err := d.Readdirnames(1); err == nil || errors.Is(err, io.EOF) {
		out.Readable = true
	}
	return out
}
