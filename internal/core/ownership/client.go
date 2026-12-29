// Package ownership finds out which files Pilot and Prism track, so Atlas
// can say for every video whether an app knows it and as what.
package ownership

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

// Record is one file an owning app tracks.
type Record struct {
	FileID string // the app's id for the file
	Path   string
	Size   int64
	// The movie or series.
	TitleID string
	Title   string
	Year    int
	// Episodes only; nil for a movie, and for an episode file whose
	// episode the app no longer lists.
	Season, Episode *int64
	EpisodeTitle    string
	Quality         string // the app's name for the quality, "Bluray-1080p"
}

// maxResponse caps what Atlas reads from one answer.
const maxResponse = 16 << 20

// pageSize is asked of both apps; Prism caps it at 250 itself.
const pageSize = 250

// Client reads file lists from Pilot and Prism through their existing
// per-title endpoints. A list is all or nothing: one failed request fails
// the whole fetch, so a half-read list is never mistaken for the truth.
type Client struct {
	http *http.Client
}

// NewClient returns a client. A nil httpClient uses one with a 30-second
// timeout per request.
func NewClient(httpClient *http.Client) *Client {
	if httpClient == nil {
		httpClient = &http.Client{Timeout: 30 * time.Second}
	}
	return &Client{http: httpClient}
}

// SetTransport makes every request go through rt, which counts and times
// them. Call it before the client is used.
func (c *Client) SetTransport(rt http.RoundTripper) { c.http.Transport = rt }

// Records returns every file the app at baseURL tracks. kind is "tv"
// (Pilot) or "movies" (Prism).
func (c *Client) Records(ctx context.Context, kind, baseURL, apiKey string) ([]Record, error) {
	base := strings.TrimRight(baseURL, "/") + "/api/v1"
	switch kind {
	case "movies":
		return c.movieRecords(ctx, base, apiKey)
	case "tv":
		return c.episodeRecords(ctx, base, apiKey)
	}
	return nil, fmt.Errorf("unknown kind %q", kind)
}

func (c *Client) get(ctx context.Context, rawURL, apiKey string, out any) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return err
	}
	req.Header.Set("X-Api-Key", apiKey)
	req.Header.Set("Accept", "application/json")
	resp, err := c.http.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxResponse+1))
	if err != nil {
		return err
	}
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("%s answered %d", req.URL.Path, resp.StatusCode)
	}
	if len(body) > maxResponse {
		return fmt.Errorf("%s: answer too large", req.URL.Path)
	}
	if err := json.Unmarshal(body, out); err != nil {
		return fmt.Errorf("%s: unreadable answer: %w", req.URL.Path, err)
	}
	return nil
}

type title struct {
	ID    string `json:"id"`
	Title string `json:"title"`
	Year  int    `json:"year"`
}

type ownerFile struct {
	ID        string `json:"id"`
	EpisodeID string `json:"episode_id"`
	Path      string `json:"path"`
	SizeBytes int64  `json:"size_bytes"`
	Quality   struct {
		Name string `json:"name"`
	} `json:"quality"`
}

// titles reads a paged list ("/movies" or "/series"); listKey is the
// field holding the items.
//
// The pages are cut by position, so a title added or removed while they
// are read shifts the rest and one can be skipped or come twice. The
// list is therefore accepted only when the app reported the same total
// on every page and the list holds exactly that many different titles;
// otherwise the fetch fails and the next one tries again.
func (c *Client) titles(ctx context.Context, base, apiKey, path, listKey string) ([]title, error) {
	var all []title
	seen := map[string]bool{}
	firstTotal := 0
	for page := 1; ; page++ {
		var raw map[string]json.RawMessage
		u := base + path + "?page=" + strconv.Itoa(page) + "&per_page=" + strconv.Itoa(pageSize)
		if err := c.get(ctx, u, apiKey, &raw); err != nil {
			return nil, err
		}
		var items []title
		var total int
		if err := json.Unmarshal(raw[listKey], &items); err != nil {
			return nil, fmt.Errorf("%s: no %q list in the answer", path, listKey)
		}
		if err := json.Unmarshal(raw["total"], &total); err != nil {
			return nil, fmt.Errorf("%s: no total in the answer", path)
		}
		if page == 1 {
			firstTotal = total
		}
		if total != firstTotal {
			return nil, fmt.Errorf("%s: the app had %d titles, then %d; the list changed while it was read", path, firstTotal, total)
		}
		for _, it := range items {
			if !seen[it.ID] {
				seen[it.ID] = true
				all = append(all, it)
			}
		}
		if len(items) == 0 || len(all) >= total {
			if len(all) != total {
				return nil, fmt.Errorf("%s: read %d titles but the app has %d; the list changed while it was read", path, len(all), total)
			}
			return all, nil
		}
		// A list that keeps growing while it is read must still end.
		if page > 10000 {
			return nil, fmt.Errorf("%s: the list did not end", path)
		}
	}
}

func (c *Client) movieRecords(ctx context.Context, base, apiKey string) ([]Record, error) {
	movies, err := c.titles(ctx, base, apiKey, "/movies", "movies")
	if err != nil {
		return nil, err
	}
	var out []Record
	for _, m := range movies {
		var files []ownerFile
		if err := c.get(ctx, base+"/movies/"+url.PathEscape(m.ID)+"/files", apiKey, &files); err != nil {
			return nil, err
		}
		for _, f := range files {
			out = append(out, Record{
				FileID: f.ID, Path: f.Path, Size: f.SizeBytes, TitleID: m.ID, Title: m.Title, Year: m.Year,
				Quality: f.Quality.Name,
			})
		}
	}
	return out, nil
}

func (c *Client) episodeRecords(ctx context.Context, base, apiKey string) ([]Record, error) {
	series, err := c.titles(ctx, base, apiKey, "/series", "series")
	if err != nil {
		return nil, err
	}
	var out []Record
	for _, s := range series {
		// Every series is asked for its files. Pilot's own count of them
		// is not relied on to skip one: were it wrong, the files of that
		// series would all look untracked.
		sid := url.PathEscape(s.ID)
		var files []ownerFile
		if err := c.get(ctx, base+"/series/"+sid+"/files", apiKey, &files); err != nil {
			return nil, err
		}
		if len(files) == 0 {
			continue
		}
		// A file names its episode by id; the numbers are on the episode.
		type episode struct {
			ID            string `json:"id"`
			SeasonNumber  int64  `json:"season_number"`
			EpisodeNumber int64  `json:"episode_number"`
			Title         string `json:"title"`
		}
		var seasons []struct {
			SeasonNumber int `json:"season_number"`
		}
		if err := c.get(ctx, base+"/series/"+sid+"/seasons", apiKey, &seasons); err != nil {
			return nil, err
		}
		episodes := map[string]episode{}
		for _, season := range seasons {
			var eps []episode
			u := base + "/series/" + sid + "/seasons/" + strconv.Itoa(season.SeasonNumber) + "/episodes"
			if err := c.get(ctx, u, apiKey, &eps); err != nil {
				return nil, err
			}
			for _, e := range eps {
				episodes[e.ID] = e
			}
		}
		for _, f := range files {
			r := Record{
				FileID: f.ID, Path: f.Path, Size: f.SizeBytes, TitleID: s.ID, Title: s.Title, Year: s.Year,
				Quality: f.Quality.Name,
			}
			if e, ok := episodes[f.EpisodeID]; ok {
				r.Season, r.Episode, r.EpisodeTitle = &e.SeasonNumber, &e.EpisodeNumber, e.Title
			}
			out = append(out, r)
		}
	}
	return out, nil
}
