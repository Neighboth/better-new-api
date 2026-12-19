package service

import (
	"fmt"
	"os"
	"path/filepath"
)

// PreflightUploadsStorage checks actual create/write/rename/delete rights for
// the shared uploads/videos tree as the runtime user. Video assets and Studio
// references are written there before publication; a bind mount with a
// different owner fails here first and is logged with a clear storage hint.
func PreflightUploadsStorage() error {
	return probeUploadDirectory("uploads/videos")
}

func probeUploadDirectory(dir string) error {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	f, err := os.CreateTemp(dir, ".write-probe-*")
	if err != nil {
		return err
	}
	name := f.Name()
	defer os.Remove(name)
	if _, err := f.Write([]byte("uploads storage probe")); err != nil {
		_ = f.Close()
		return err
	}
	if err := f.Close(); err != nil {
		return err
	}
	renamed := filepath.Join(dir, filepath.Base(name)+".renamed")
	if err := os.Rename(name, renamed); err != nil {
		return err
	}
	defer os.Remove(renamed)
	if err := os.Remove(renamed); err != nil {
		return fmt.Errorf("remove probe: %w", err)
	}
	return nil
}
