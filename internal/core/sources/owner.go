package sources

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

// OwnerLibrary is a library as Pilot or Prism reports it. Prism has no
// folder format.
type OwnerLibrary struct {
	ID           string `json:"id"`
	Name         string `json:"name"`
	RootPath     string `json:"root_path"`
	NamingFormat string `json:"naming_format"`
	FolderFormat string `json:"folder_format"`
}

// maxOwnerResponse caps what Atlas reads from another app's answer.
const maxOwnerResponse = 4 << 20

// OwnerClient asks a library-owning app (Pilot, Prism) about itself.
type OwnerClient struct {
	http *http.Client
}

// NewOwnerClient returns a client. A nil httpClient uses one with a
// 15-second timeout.
func NewOwnerClient(httpClient *http.Client) *OwnerClient {
	if httpClient == nil {
		httpClient = &http.Client{Timeout: 15 * time.Second}
	}
	return &OwnerClient{http: httpClient}
}

// SetTransport makes every request go through rt, which counts and times
// them. Call it before the client is used.
func (c *OwnerClient) SetTransport(rt http.RoundTripper) { c.http.Transport = rt }

// Libraries returns the app's libraries: GET /api/v1/libraries, the same
// route in Pilot and Prism.
func (c *OwnerClient) Libraries(ctx context.Context, baseURL, apiKey string) ([]OwnerLibrary, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, strings.TrimRight(baseURL, "/")+"/api/v1/libraries", nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("X-Api-Key", apiKey)
	req.Header.Set("Accept", "application/json")
	resp, err := c.http.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxOwnerResponse))
	if err != nil {
		return nil, err
	}
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("answered %d", resp.StatusCode)
	}
	var out []OwnerLibrary
	if err := json.Unmarshal(body, &out); err != nil {
		return nil, fmt.Errorf("unreadable answer: %w", err)
	}
	return out, nil
}
