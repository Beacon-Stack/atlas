package config

import (
	"bytes"
	"encoding/json"
	"fmt"
	"log/slog"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"
)

// A Secret holds the API key, the Pulse key and the password hash. However
// one is printed, logged or serialized, alone or inside the config, its
// value must not come out.
func TestSecret_NeverPrintsItsValue(t *testing.T) {
	const value = "f00dfacef00dface"
	s := Secret(value)
	cfg := Config{}
	cfg.Auth.APIKey = s
	cfg.Pulse.APIKey = s

	var text, jsonLog bytes.Buffer
	slog.New(slog.NewTextHandler(&text, nil)).Info("x", "key", s, "config", cfg, "ptr", &s)
	slog.New(slog.NewJSONHandler(&jsonLog, nil)).Info("x", "key", s, "config", cfg, "ptr", &s)
	asJSON, err := json.Marshal(map[string]any{"key": s, "config": cfg, "ptr": &s})
	if err != nil {
		t.Fatal(err)
	}
	asYAML, err := yaml.Marshal(map[string]any{"key": s, "config": cfg})
	if err != nil {
		t.Fatal(err)
	}

	for name, out := range map[string]string{
		"String":    s.String(),
		"%s":        fmt.Sprintf("key %s", s),
		"%v":        fmt.Sprintf("%v", s),
		"%+v":       fmt.Sprintf("%+v", cfg),
		"%#v":       fmt.Sprintf("%#v", cfg),
		"%q":        fmt.Sprintf("%q", s),
		"Sprint":    fmt.Sprint(s, &s),
		"error":     fmt.Errorf("bad key %s: %w", s, fmt.Errorf("%v", cfg)).Error(),
		"slog text": text.String(),
		"slog json": jsonLog.String(),
		"json":      string(asJSON),
		"yaml":      string(asYAML),
	} {
		if strings.Contains(out, value) {
			t.Errorf("%s reveals the secret: %s", name, out)
		}
		if !strings.Contains(out, "***") {
			t.Errorf("%s = %s; want the secret shown as ***", name, out)
		}
	}
	if s.Value() != value {
		t.Errorf("Value() = %q; want the secret itself", s.Value())
	}
}
