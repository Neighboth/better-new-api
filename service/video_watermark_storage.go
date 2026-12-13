package service

import (
	"fmt"
	"os"
	"path/filepath"
	"sync"

	"github.com/QuantumNous/new-api/setting/operation_setting"
)

// Serializes config commits and post-commit cleanup within this process. Draft
// uploads have unique names and never modify the active design.
var VideoWatermarkSaveMu sync.Mutex

// PreflightVideoWatermarkStorage checks actual create/write/rename/delete rights
// as the runtime user. It neither changes permissions nor falls back elsewhere.
func PreflightVideoWatermarkStorage() error {
	if err := os.MkdirAll(VideoWatermarkDir, 0755); err != nil {
		return err
	}
	f, err := os.CreateTemp(VideoWatermarkDir, ".write-probe-*")
	if err != nil {
		return err
	}
	name := f.Name()
	defer os.Remove(name)
	if _, err := f.Write([]byte("watermark storage probe")); err != nil {
		_ = f.Close()
		return err
	}
	if err := f.Close(); err != nil {
		return err
	}
	if err := os.Rename(name, name+".renamed"); err != nil {
		return err
	}
	defer os.Remove(name + ".renamed")
	return os.Remove(name + ".renamed")
}

// Check new manifest references before committing them. Legacy settings without
// manifest fields remain readable; clients cannot supply filesystem paths.
func ValidateVideoWatermarkAssets(cfg operation_setting.VideoWatermarkConfig) error {
	for _, name := range []string{cfg.LogoFile, cfg.TextFile, cfg.CombinedFile} {
		if name == "" {
			continue
		}
		if !operation_setting.IsVideoWatermarkRenderFile(name) {
			return fmt.Errorf("invalid watermark render reference")
		}
		info, err := os.Lstat(filepath.Join(VideoWatermarkDir, name))
		if err != nil || !info.Mode().IsRegular() {
			return fmt.Errorf("watermark render is unavailable; render and save the design again")
		}
	}
	return nil
}
