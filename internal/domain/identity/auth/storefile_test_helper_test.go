package auth

import (
	"os"
	"path/filepath"
	"testing"
)

// writeRawStore writes a principals.json with the exact given content — the
// hand-shaped legacy/edge-case documents the loader must judge.
func writeRawStore(t *testing.T, dir, content string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(dir, PrincipalsFileName), []byte(content), 0o600); err != nil {
		t.Fatalf("write store: %v", err)
	}
}

// readPrincipalsFile decodes a store file into its records.
func readPrincipalsFile(path string) ([]principalRecord, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	s, err := parseStore(path, data)
	if err != nil {
		return nil, err
	}
	return s.entries, nil
}
