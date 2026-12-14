package main

import (
	"os"
	"path/filepath"
	"testing"
)

func TestInsideRoot(t *testing.T) {
	root, _ := filepath.EvalSymlinks(t.TempDir())
	cfg.RootDir = root
	os.MkdirAll(filepath.Join(root, "proj"), 0o755)
	os.MkdirAll(filepath.Join(root, "..sneaky"), 0o755)
	os.WriteFile(filepath.Join(root, "file"), nil, 0o644)

	ok := []string{root, filepath.Join(root, "proj"), filepath.Join(root, "..sneaky")}
	for _, p := range ok {
		if _, err := insideRoot(p); err != nil {
			t.Errorf("insideRoot(%q) = %v, want ok", p, err)
		}
	}
	bad := []string{filepath.Dir(root), filepath.Join(root, "proj", "..", ".."), filepath.Join(root, "file"), filepath.Join(root, "missing"), ""}
	for _, p := range bad {
		if _, err := insideRoot(p); err == nil {
			t.Errorf("insideRoot(%q) = ok, want error", p)
		}
	}
}
