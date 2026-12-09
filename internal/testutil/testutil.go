// Package testutil holds helpers shared by tests in several packages.
package testutil

import (
	"database/sql"
	"os"
	"path/filepath"
	"testing"

	"github.com/beacon-stack/atlas/internal/config"
	"github.com/beacon-stack/atlas/internal/db"
)

// DB opens a migrated database in a temp folder.
func DB(t *testing.T) *sql.DB {
	t.Helper()
	d, err := db.Open(config.DatabaseConfig{Path: filepath.Join(t.TempDir(), "atlas.db")})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = d.Close() })
	if err := db.Migrate(d.SQL); err != nil {
		t.Fatal(err)
	}
	return d.SQL
}

// MediaRoot creates an empty media folder and returns its symlink-free path.
func MediaRoot(t *testing.T) string {
	t.Helper()
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	root := filepath.Join(dir, "media")
	if err := os.Mkdir(root, 0o755); err != nil {
		t.Fatal(err)
	}
	return root
}

// WriteFile creates a file (and its folders) and returns its path.
func WriteFile(t *testing.T, path, content string) string {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	//nolint:gosec // stands in for a media file, which is world-readable
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	return path
}

// Exists reports whether a file is there.
func Exists(path string) bool {
	_, err := os.Lstat(path)
	return err == nil
}
