package db

import (
	"os"
	"path/filepath"
	"sort"
	"testing"

	"github.com/pressly/goose/v3"

	"github.com/beacon-stack/atlas/internal/config"
)

func openTestDB(t *testing.T) *DB {
	t.Helper()
	d, err := Open(config.DatabaseConfig{Path: filepath.Join(t.TempDir(), "atlas.db")})
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	t.Cleanup(func() { _ = d.Close() })
	return d
}

func TestOpen_RequiresPath(t *testing.T) {
	if _, err := Open(config.DatabaseConfig{}); err == nil {
		t.Fatal("expected an error for an empty database path")
	}
}

func TestMigrate_CreatesSchema(t *testing.T) {
	d := openTestDB(t)
	if err := Migrate(d.SQL); err != nil {
		t.Fatalf("Migrate: %v", err)
	}
	// Running again must be a no-op, as it is on every restart.
	if err := Migrate(d.SQL); err != nil {
		t.Fatalf("second Migrate: %v", err)
	}

	rows, err := d.SQL.Query(`SELECT name FROM sqlite_master WHERE type = 'table' AND name NOT LIKE 'sqlite_%' AND name != 'goose_db_version'`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var got []string
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			t.Fatal(err)
		}
		got = append(got, name)
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	sort.Strings(got)
	want := []string{"duplicate_ignores", "file_probe_raw", "files", "libraries", "name_proposals", "owner_records", "removal_requests", "sources", "streams", "unreadable_folders"}
	if len(got) != len(want) {
		t.Fatalf("tables = %v; want %v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("tables = %v; want %v", got, want)
		}
	}
}

// The schema relies on these pragmas: foreign keys for the ON DELETE
// rules, WAL so the UI can read while a scan writes.
func TestOpen_Pragmas(t *testing.T) {
	d := openTestDB(t)
	var fk int
	if err := d.SQL.QueryRow(`PRAGMA foreign_keys`).Scan(&fk); err != nil || fk != 1 {
		t.Fatalf("foreign_keys = %d, %v; want 1", fk, err)
	}
	var mode string
	if err := d.SQL.QueryRow(`PRAGMA journal_mode`).Scan(&mode); err != nil || mode != "wal" {
		t.Fatalf("journal_mode = %q, %v; want wal", mode, err)
	}
}

func TestSchema_Constraints(t *testing.T) {
	d := openTestDB(t)
	if err := Migrate(d.SQL); err != nil {
		t.Fatal(err)
	}
	const now = "2026-01-01T00:00:00Z"
	mustExec := func(q string, args ...any) {
		t.Helper()
		if _, err := d.SQL.Exec(q, args...); err != nil {
			t.Fatalf("%s: %v", q, err)
		}
	}
	mustFail := func(why, q string, args ...any) {
		t.Helper()
		if _, err := d.SQL.Exec(q, args...); err == nil {
			t.Fatalf("%s: expected the insert to be rejected", why)
		}
	}

	mustExec(`INSERT INTO sources (id, pulse_service_id, name, kind, api_url, created_at, updated_at) VALUES ('s1', 'p1', 'Prism', 'movies', 'http://prism:8282', ?, ?)`, now, now)
	mustFail("same Pulse service twice",
		`INSERT INTO sources (id, pulse_service_id, name, kind, api_url, created_at, updated_at) VALUES ('s2', 'p1', 'Prism', 'movies', 'http://prism:8282', ?, ?)`, now, now)
	mustFail("unknown kind",
		`INSERT INTO sources (id, pulse_service_id, name, kind, api_url, created_at, updated_at) VALUES ('s3', 'p3', 'X', 'music', 'http://x', ?, ?)`, now, now)

	mustExec(`INSERT INTO libraries (id, source_id, owner_library_id, name, root_path, created_at, updated_at) VALUES ('l1', 's1', 'o1', 'Movies', '/data/media/movies', ?, ?)`, now, now)
	mustFail("same library of one source twice",
		`INSERT INTO libraries (id, source_id, owner_library_id, name, root_path, created_at, updated_at) VALUES ('l2', 's1', 'o1', 'Movies', '/data/media/movies', ?, ?)`, now, now)
	mustFail("unknown state",
		`INSERT INTO libraries (id, source_id, owner_library_id, name, root_path, state, created_at, updated_at) VALUES ('l3', 's1', 'o3', 'M', '/m', 'gone', ?, ?)`, now, now)
	mustFail("library without a source",
		`INSERT INTO libraries (id, source_id, owner_library_id, name, root_path, created_at, updated_at) VALUES ('l4', 'nope', 'o4', 'M', '/m', ?, ?)`, now, now)

	// Removing a source removes its libraries.
	mustExec(`DELETE FROM sources WHERE id = 's1'`)
	var n int
	if err := d.SQL.QueryRow(`SELECT COUNT(*) FROM libraries`).Scan(&n); err != nil {
		t.Fatal(err)
	}
	if n != 0 {
		t.Errorf("libraries after deleting their source = %d; want 0", n)
	}
}

func TestMigrate_DownAndUp(t *testing.T) {
	d := openTestDB(t)
	if err := Migrate(d.SQL); err != nil {
		t.Fatal(err)
	}
	if err := goose.DownTo(d.SQL, "migrations", 0); err != nil {
		t.Fatalf("down: %v", err)
	}
	if err := Migrate(d.SQL); err != nil {
		t.Fatalf("up after down: %v", err)
	}
}

// The database lists every file in the library, so only its owner may
// read it, including a file created wide open by something else.
func TestOpen_RestrictsFileMode(t *testing.T) {
	path := filepath.Join(t.TempDir(), "atlas.db")
	if err := os.WriteFile(path, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	d, err := Open(config.DatabaseConfig{Path: path})
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	if err := Migrate(d.SQL); err != nil {
		t.Fatal(err)
	}
	for _, p := range []string{path, path + "-wal", path + "-shm"} {
		info, err := os.Stat(p)
		if err != nil {
			continue // not every journal file exists at every moment
		}
		if mode := info.Mode().Perm(); mode != 0o600 {
			t.Errorf("%s has mode %o, want 600", filepath.Base(p), mode)
		}
	}
}
