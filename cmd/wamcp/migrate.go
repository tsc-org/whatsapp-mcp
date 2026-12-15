package main

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
)

const sessionDBName = "session.db"

// sqliteSidecars are the WAL-mode companion files that must travel with the db.
var sqliteSidecars = []string{"-wal", "-shm"}

// migrateLegacyData copies the session database from the pre-fork data
// directory (~/.whasapo) into newDir, so existing users keep their pairing
// and message history. It never overwrites an existing database in newDir.
func migrateLegacyData(legacyDir, newDir string) (bool, error) {
	src := filepath.Join(legacyDir, sessionDBName)
	dst := filepath.Join(newDir, sessionDBName)

	if _, err := os.Stat(dst); err == nil {
		return false, nil
	}
	if _, err := os.Stat(src); errors.Is(err, os.ErrNotExist) {
		return false, nil
	} else if err != nil {
		return false, fmt.Errorf("stat legacy db: %w", err)
	}

	if err := os.MkdirAll(newDir, 0o700); err != nil {
		return false, fmt.Errorf("create data dir: %w", err)
	}

	// Sidecars first, db last: a crash mid-copy leaves no session.db in newDir,
	// so the next start retries the migration instead of using a partial copy.
	for _, suffix := range sqliteSidecars {
		err := copyFile(src+suffix, dst+suffix)
		if err != nil && !errors.Is(err, os.ErrNotExist) {
			return false, fmt.Errorf("copy %s: %w", sessionDBName+suffix, err)
		}
	}
	if err := copyFile(src, dst); err != nil {
		return false, fmt.Errorf("copy %s: %w", sessionDBName, err)
	}
	return true, nil
}

func copyFile(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()

	tmp := dst + ".tmp"
	out, err := os.OpenFile(tmp, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		out.Close()
		os.Remove(tmp)
		return err
	}
	if err := out.Close(); err != nil {
		os.Remove(tmp)
		return err
	}
	return os.Rename(tmp, dst)
}

// legacyDataDir returns the data directory used by upstream whasapo.
func legacyDataDir() string {
	return platformDataDir("whasapo")
}
