package main

import (
	"os"
	"path/filepath"
	"testing"
)

func writeFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
}

func readFile(t *testing.T, path string) string {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read %s: %v", path, err)
	}
	return string(b)
}

func TestMigrateLegacyData(t *testing.T) {
	tests := []struct {
		name         string
		legacyFiles  map[string]string
		newFiles     map[string]string
		wantMigrated bool
		wantFiles    map[string]string
		absentFiles  []string
	}{
		{
			name:         "copies db with wal and shm when new dir is empty",
			legacyFiles:  map[string]string{"session.db": "db", "session.db-wal": "wal", "session.db-shm": "shm"},
			wantMigrated: true,
			wantFiles:    map[string]string{"session.db": "db", "session.db-wal": "wal", "session.db-shm": "shm"},
		},
		{
			name:         "copies db alone when no wal files exist",
			legacyFiles:  map[string]string{"session.db": "db"},
			wantMigrated: true,
			wantFiles:    map[string]string{"session.db": "db"},
			absentFiles:  []string{"session.db-wal", "session.db-shm"},
		},
		{
			name:         "does nothing when legacy dir has no db",
			wantMigrated: false,
			absentFiles:  []string{"session.db"},
		},
		{
			name:         "never overwrites existing new db",
			legacyFiles:  map[string]string{"session.db": "old"},
			newFiles:     map[string]string{"session.db": "new"},
			wantMigrated: false,
			wantFiles:    map[string]string{"session.db": "new"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			root := t.TempDir()
			legacyDir := filepath.Join(root, ".whasapo")
			newDir := filepath.Join(root, ".wamcp")
			for name, content := range tt.legacyFiles {
				writeFile(t, filepath.Join(legacyDir, name), content)
			}
			for name, content := range tt.newFiles {
				writeFile(t, filepath.Join(newDir, name), content)
			}

			migrated, err := migrateLegacyData(legacyDir, newDir)
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if migrated != tt.wantMigrated {
				t.Errorf("migrated = %v, want %v", migrated, tt.wantMigrated)
			}
			for name, want := range tt.wantFiles {
				if got := readFile(t, filepath.Join(newDir, name)); got != want {
					t.Errorf("%s = %q, want %q", name, got, want)
				}
			}
			for _, name := range tt.absentFiles {
				if _, err := os.Stat(filepath.Join(newDir, name)); !os.IsNotExist(err) {
					t.Errorf("%s should not exist", name)
				}
			}
		})
	}
}
