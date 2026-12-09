// Package config loads Atlas's configuration from config.yaml and
// ATLAS_* environment variables.
package config

import "time"

// Config holds all application configuration.
// Values are loaded from config.yaml and can be overridden by
// ATLAS_* environment variables (e.g. ATLAS_SERVER_PORT=8888).
type Config struct {
	Server   ServerConfig   `mapstructure:"server"`
	Database DatabaseConfig `mapstructure:"database"`
	Log      LogConfig      `mapstructure:"log"`
	Auth     AuthConfig     `mapstructure:"auth"`
	Media    MediaConfig    `mapstructure:"media"`
	Scan     ScanConfig     `mapstructure:"scan"`
	Pulse    PulseConfig    `mapstructure:"pulse"`

	// ConfigFile is the path of the config file that was loaded, if any.
	// Empty when running on defaults/env vars only.
	ConfigFile string `mapstructure:"-"`
}

// ServerConfig controls the HTTP server.
type ServerConfig struct {
	Host string `mapstructure:"host"`
	Port int    `mapstructure:"port"`
	// TrustedProxies are reverse proxies in front of Atlas, as IPs or
	// CIDRs. A request from one of them must carry X-Forwarded-For (or a
	// similar header) naming the real client; without it, the client is
	// treated as remote and must log in.
	TrustedProxies []string `mapstructure:"trusted_proxies"`
	// AllowedHosts are extra host names under which browsers on your
	// network may open Atlas without logging in. IP addresses, localhost,
	// single-label names (http://nas:8888) and .local/.lan/.home.arpa/
	// .internal names are always allowed.
	AllowedHosts []string `mapstructure:"allowed_hosts"`
}

// DatabaseConfig configures the SQLite database.
type DatabaseConfig struct {
	// Path is the SQLite database file location.
	Path string `mapstructure:"path"`
}

// LogConfig controls log output format and verbosity.
type LogConfig struct {
	// Level is one of: debug, info, warn, error. Default: info.
	Level string `mapstructure:"level"`
	// Format is one of: json, text. Default: json.
	Format string `mapstructure:"format"`
}

// AuthConfig controls who can reach the API and UI.
type AuthConfig struct {
	// APIKey authenticates scripts and other services (X-Api-Key).
	APIKey Secret `mapstructure:"api_key"`
	// Required is "disabled_for_local" (default: browsers on your own
	// network open the UI without logging in) or "enabled" (everyone
	// logs in).
	Required string `mapstructure:"required"`
	// Username and PasswordHash are the browser login. PasswordHash is
	// set from Settings; it is never the plain password.
	Username     string `mapstructure:"username"`
	PasswordHash Secret `mapstructure:"password_hash"`
}

// MediaConfig describes which folders Atlas may look at.
type MediaConfig struct {
	// Roots are the outer bound: Atlas never reads or changes a file
	// outside every root, whatever library path another app reports.
	// These must be the same paths Pilot and Prism use for the library
	// (the shared /data mount). Default: ["/data"].
	Roots []string `mapstructure:"roots"`
	// Exclude lists folders inside the roots that Atlas never scans or
	// touches, such as the download folder a torrent client seeds from.
	Exclude []string `mapstructure:"exclude"`
	// FFprobePath is the ffprobe binary used to read each file's
	// streams. Empty searches $PATH; when ffprobe is not found, files
	// are listed without stream data.
	FFprobePath string `mapstructure:"ffprobe_path"`
}

// ScanConfig controls how Atlas reads the library folders.
type ScanConfig struct {
	// Interval is how often every library is scanned. Default: 24h.
	Interval time.Duration `mapstructure:"interval"`
	// StallTimeout is how long a folder may stay silent before a scan of
	// it is abandoned (a network share that went offline). Default: 2m.
	StallTimeout time.Duration `mapstructure:"stall_timeout"`
	// ProbeWorkers is how many files ffprobe reads at the same time.
	// Default: 2. More is faster and loads the disk more.
	ProbeWorkers int `mapstructure:"probe_workers"`
}

// PulseConfig holds optional Beacon Pulse integration settings.
type PulseConfig struct {
	URL    string `mapstructure:"url"`
	APIKey Secret `mapstructure:"api_key"`
	// APIKeyFile points at a file (typically /run/secrets/*) containing
	// Pulse's API key. When non-empty, its contents replace APIKey at
	// load time.
	APIKeyFile string `mapstructure:"api_key_file"`
}
