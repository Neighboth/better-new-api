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

// PreflightVideoWatermarkStorage checks actual create/write/delete rights as
// the runtime user. Watermark upload writers do not rename files, so the probe
// intentionally does not require rename support from the backing filesystem.
func PreflightVideoWatermarkStorage() error {
	return EnsureWritableStorageDir(VideoWatermarkDir)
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
