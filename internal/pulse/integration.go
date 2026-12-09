// Package pulse integrates Atlas with the Pulse control plane. When
// configured, Atlas registers itself on startup and sends heartbeats, and
// uses the same client to find the apps whose libraries it inventories.
package pulse

import (
	"log/slog"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/beacon-stack/pulse/pkg/sdk"

	"github.com/beacon-stack/atlas/internal/config"
	"github.com/beacon-stack/atlas/internal/version"
)

const (
	// ServiceType is the type Atlas registers under in Pulse.
	ServiceType = "library-manager"
	// CapabilityInventory is the capability other services look for.
	CapabilityInventory = "library_inventory"
)

// Capabilities is what Atlas declares to Pulse on registration. It must
// hold no "content:*" entry: Pulse assigns indexers to every service that
// declares one, and other apps take such a service for Pilot or Prism.
var Capabilities = []string{CapabilityInventory}

// Integration wraps the Pulse SDK client.
type Integration struct {
	Client *sdk.Client
	logger *slog.Logger
}

// New creates and registers with Pulse using retry/backoff. Returns nil
// (not an error) if Pulse is not configured (empty URL). Returns nil + error
// if Pulse is configured but unreachable after retries; the caller should
// continue in standalone mode.
//
// serviceAPIKey is this Atlas instance's own API key. It is sent during
// registration so other apps can discover and authenticate with Atlas
// through Pulse's service registry.
//
// New blocks while it retries (up to about two minutes), so callers that
// must not delay startup run it in a goroutine.
func New(cfg config.PulseConfig, serverHost string, serverPort int, serviceAPIKey string, logger *slog.Logger) (*Integration, error) {
	if cfg.URL == "" {
		logger.Info("pulse integration disabled (no URL configured)")
		return nil, nil
	}

	apiKey := cfg.APIKey.Value()
	if apiKey == "" {
		discovered := discoverAPIKey()
		if discovered == "" {
			logger.Info("pulse integration disabled: no API key configured and none found in ~/.config/pulse/config.yaml")
			return nil, nil
		}
		apiKey = discovered
		logger.Info("pulse: using the API key from the local Pulse config file")
	}

	apiURL := AdvertiseURL(serverHost, serverPort)

	client, err := sdk.NewWithRetry(sdk.Config{
		PulseURL:      cfg.URL,
		APIKey:        apiKey,
		ServiceName:   version.AppName,
		ServiceType:   ServiceType,
		APIURL:        apiURL,
		HealthURL:     apiURL + "/health",
		Version:       version.Version,
		ServiceAPIKey: serviceAPIKey,
		Capabilities:  Capabilities,
		Logger:        logger,
	})
	if err != nil {
		return nil, err
	}
	if client == nil {
		return nil, nil
	}

	return &Integration{Client: client, logger: logger}, nil
}

// AdvertiseURL is the address Atlas tells Pulse it can be reached at. When
// the server binds to every interface, the bind address is useless to
// other machines, so ADVERTISE_HOST is used, then the system hostname
// (which resolves inside a Docker network), then localhost.
func AdvertiseURL(serverHost string, serverPort int) string {
	host := serverHost
	if host == "" || host == "0.0.0.0" || host == "::" {
		host = "localhost"
		if h := os.Getenv("ADVERTISE_HOST"); h != "" {
			host = h
		} else if h, err := os.Hostname(); err == nil && h != "" {
			host = h
		}
	}
	return "http://" + net.JoinHostPort(host, strconv.Itoa(serverPort))
}

// Close stops heartbeats. It does not deregister: the service stays
// registered so Pulse can show it as offline.
func (i *Integration) Close() {
	if i != nil && i.Client != nil {
		i.Client.Close()
	}
}

// discoverAPIKey reads Pulse's API key from its local config file, so the
// two work together with no setup when they run on the same machine.
func discoverAPIKey() string {
	home, err := os.UserHomeDir()
	if err != nil {
		return ""
	}
	return apiKeyFromPulseConfig(filepath.Join(home, ".config", "pulse", "config.yaml"))
}

func apiKeyFromPulseConfig(path string) string {
	data, err := os.ReadFile(path)
	if err != nil {
		return ""
	}
	for _, line := range strings.Split(string(data), "\n") {
		trimmed := strings.TrimLeft(line, " \t")
		if value, ok := strings.CutPrefix(trimmed, "api_key:"); ok {
			value = strings.Trim(strings.TrimSpace(value), `"'`)
			if value != "" && value != "***" {
				return value
			}
		}
	}
	return ""
}
