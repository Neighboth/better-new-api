package service

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"image"
	_ "image/png"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	operation_setting "github.com/QuantumNous/new-api/setting/operation_setting"
)

const (
	VideoWatermarkDir          = "uploads/videos/watermark"
	VideoWatermarkCombinedFile = "stamp_combined.png"
	VideoWatermarkLogoFile     = "stamp_logo.png"
	VideoWatermarkTextFile     = "stamp_text.png"
)

// ShouldApplyVideoWatermark checks whether a generated video for (userID, modelName)
// should receive the configured site watermark, honoring model and user-group exemptions.
func ShouldApplyVideoWatermark(userID int, modelName string) bool {
	if !operation_setting.IsVideoWatermarkEnabled() {
		return false
	}
	cfg := operation_setting.GetVideoWatermarkConfig()
	for _, exempt := range cfg.ExemptUsers {
		if exempt > 0 && exempt == userID {
			return false
		}
	}
	if strings.TrimSpace(cfg.LogoURL) == "" && strings.TrimSpace(cfg.Text) == "" {
		return false
	}
	normModel := strings.ToLower(strings.TrimSpace(modelName))
	if normModel != "" {
		for _, exempt := range cfg.ExemptModels {
			if strings.ToLower(strings.TrimSpace(exempt)) == normModel {
				return false
			}
		}
	}
	if userID > 0 && len(cfg.ExemptGroups) > 0 {
		if userGroup, err := model.GetUserGroup(userID, false); err == nil {
			normGroup := strings.ToLower(strings.TrimSpace(userGroup))
			if normGroup != "" {
				for _, eg := range cfg.ExemptGroups {
					if strings.ToLower(strings.TrimSpace(eg)) == normGroup {
						return false
					}
				}
			}
		}
	}
	return true
}

func probeVideoDimensions(ctx context.Context, videoPath string) (int, int, bool) {
	ffprobeBin := FindFFprobe()
	if ffprobeBin == "" {
		return 1280, 720, false
	}
	pCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	out, err := exec.CommandContext(
		pCtx,
		ffprobeBin,
		"-v", "error",
		"-select_streams", "v:0",
		"-show_entries", "stream=width,height",
		"-of", "csv=s=x:p=0",
		videoPath,
	).Output()
	if err != nil {
		return 1280, 720, false
	}
	parts := strings.Split(strings.TrimSpace(string(out)), "x")
	if len(parts) != 2 {
		return 1280, 720, false
	}
	w, errW := strconv.Atoi(strings.TrimSpace(parts[0]))
	h, errH := strconv.Atoi(strings.TrimSpace(parts[1]))
	if errW != nil || errH != nil || w < 64 || h < 64 {
		return 1280, 720, false
	}
	return w, h, true
}

func readPNGDimensions(path string) (int, int, bool) {
	f, err := os.Open(path)
	if err != nil {
		return 0, 0, false
	}
	defer f.Close()
	cfg, _, err := image.DecodeConfig(f)
	if err != nil || cfg.Width <= 0 || cfg.Height <= 0 {
		return 0, 0, false
	}
	return cfg.Width, cfg.Height, true
}

func computeOverlayPlacement(videoW, videoH, stampW, stampH int, widthPct, centerXPct, centerYPct float64) (outW, outH, posX, posY int) {
	if widthPct <= 0 {
		widthPct = 22
	}
	if widthPct > 85 {
		widthPct = 85
	}
	ratio := float64(stampW) / float64(stampH)
	if ratio <= 0 || math.IsNaN(ratio) || math.IsInf(ratio, 0) {
		ratio = 1
	}
	// Scale relative to video width, capped so portrait videos never overflow vertically.
	targetW := int(math.Round(float64(videoW) * (widthPct / 100.0)))
	targetH := int(math.Round(float64(targetW) / ratio))
	maxH := int(math.Round(float64(videoH) * 0.45))
	if maxH > 0 && targetH > maxH {
		targetH = maxH
		targetW = int(math.Round(float64(targetH) * ratio))
	}
	if targetW < 10 {
		targetW = 10
		targetH = int(math.Max(8, math.Round(float64(targetW)/ratio)))
	}
	if targetW > videoW {
		targetW = videoW
		targetH = int(math.Max(8, math.Round(float64(targetW)/ratio)))
	}
	// Even dimensions keep chroma subsampling clean across codecs.
	if targetW%2 != 0 {
		targetW++
	}
	if targetH%2 != 0 {
		targetH++
	}
	cx := math.Max(0, math.Min(100, centerXPct)) / 100.0
	cy := math.Max(0, math.Min(100, centerYPct)) / 100.0
	posX = int(math.Round(float64(videoW)*cx - float64(targetW)/2.0))
	posY = int(math.Round(float64(videoH)*cy - float64(targetH)/2.0))
	if posX < 8 {
		posX = 8
	}
	if posY < 8 {
		posY = 8
	}
	if posX+targetW > videoW-8 {
		posX = videoW - targetW - 8
		if posX < 0 {
			posX = 0
		}
	}
	if posY+targetH > videoH-8 {
		posY = videoH - targetH - 8
		if posY < 0 {
			posY = 0
		}
	}
	return targetW, targetH, posX, posY
}

type watermarkLayer struct {
	path     string
	widthPct float64
	centerX  float64
	centerY  float64
}

func resolveWatermarkLayers(cfg operation_setting.VideoWatermarkConfig) []watermarkLayer {
	var layers []watermarkLayer
	// Always prefer independent logo + text layers when present so each element
	// keeps its own independent position and scale; fall back to legacy combined
	// stamp only for configs saved before independent-only mode.
	logoStamp := filepath.Join(VideoWatermarkDir, VideoWatermarkLogoFile)
	if cfg.LogoFile != "" {
		logoStamp = ""
		if operation_setting.IsVideoWatermarkRenderFile(cfg.LogoFile) {
			logoStamp = filepath.Join(VideoWatermarkDir, cfg.LogoFile)
		}
	}
	if _, err := os.Stat(logoStamp); err == nil && strings.TrimSpace(cfg.LogoURL) != "" {
		wPct := cfg.LogoWidthPct
		if wPct <= 0 {
			wPct = cfg.LogoScale
		}
		layers = append(layers, watermarkLayer{
			path:     logoStamp,
			widthPct: wPct,
			centerX:  cfg.LogoX,
			centerY:  cfg.LogoY,
		})
	}
	textStamp := filepath.Join(VideoWatermarkDir, VideoWatermarkTextFile)
	if cfg.TextFile != "" {
		textStamp = ""
		if operation_setting.IsVideoWatermarkRenderFile(cfg.TextFile) {
			textStamp = filepath.Join(VideoWatermarkDir, cfg.TextFile)
		}
	}
	if _, err := os.Stat(textStamp); err == nil && strings.TrimSpace(cfg.Text) != "" {
		wPct := cfg.TextWidthPct
		if wPct <= 0 {
			wPct = 24
		}
		layers = append(layers, watermarkLayer{
			path:     textStamp,
			widthPct: wPct,
			centerX:  cfg.TextX,
			centerY:  cfg.TextY,
		})
	}
	if len(layers) > 0 {
		return layers
	}
	combined := filepath.Join(VideoWatermarkDir, VideoWatermarkCombinedFile)
	if cfg.CombinedFile != "" {
		combined = ""
		if operation_setting.IsVideoWatermarkRenderFile(cfg.CombinedFile) {
			combined = filepath.Join(VideoWatermarkDir, cfg.CombinedFile)
		}
	}
	if _, err := os.Stat(combined); err == nil && strings.TrimSpace(cfg.LogoURL)+strings.TrimSpace(cfg.Text) != "" && (cfg.LayoutMode != "independent" || (cfg.LogoFile == "" && cfg.TextFile == "")) {
		wPct := cfg.StampWidthPct
		if wPct <= 0 {
			wPct = cfg.GroupScale
		}
		if wPct <= 0 {
			wPct = 24
		}
		layers = append(layers, watermarkLayer{
			path:     combined,
			widthPct: wPct,
			centerX:  cfg.GroupX,
			centerY:  cfg.GroupY,
		})
		return layers
	}
	// Fallback: direct uploaded logo file if rendered stamp has not been saved yet.
	if candidate := videoWatermarkLogoAssetPath(VideoWatermarkDir, cfg.LogoURL); candidate != "" {
		if _, err := os.Stat(candidate); err == nil {
			layers = append(layers, watermarkLayer{
				path:     candidate,
				widthPct: cfg.LogoScale,
				centerX:  cfg.LogoX,
				centerY:  cfg.LogoY,
			})
		}
	}
	return layers
}

// CleanupUnusedVideoWatermarkAssets removes uploaded and rendered watermark
// files that are no longer referenced by the newly saved settings.
func CleanupUnusedVideoWatermarkAssets(previous, next operation_setting.VideoWatermarkConfig) error {
	return cleanupUnusedVideoWatermarkAssetsAt(VideoWatermarkDir, previous, next)
}

func cleanupUnusedVideoWatermarkAssetsAt(root string, previous, next operation_setting.VideoWatermarkConfig) error {
	var paths []string
	// Keep every file still referenced by the committed manifest, even when a
	// layer reuses the same rendered asset in another slot.
	used := make(map[string]bool)
	for _, name := range []string{next.LogoFile, next.TextFile, next.CombinedFile} {
		if operation_setting.IsVideoWatermarkRenderFile(name) {
			used[filepath.Join(root, name)] = true
		}
	}
	for _, name := range []string{previous.LogoFile, previous.TextFile, previous.CombinedFile} {
		if operation_setting.IsVideoWatermarkRenderFile(name) {
			paths = append(paths, filepath.Join(root, name))
		}
	}
	previousLogo := videoWatermarkLogoAssetPath(root, previous.LogoURL)
	nextLogo := videoWatermarkLogoAssetPath(root, next.LogoURL)
	if previousLogo != "" && previousLogo != nextLogo {
		paths = append(paths, previousLogo)
	}
	if previous.LogoURL != next.LogoURL || strings.TrimSpace(next.LogoURL) == "" || next.LogoFile != "" {
		paths = append(paths, filepath.Join(root, VideoWatermarkLogoFile))
	}
	if previous.Text != next.Text || strings.TrimSpace(next.Text) == "" || next.TextFile != "" {
		paths = append(paths, filepath.Join(root, VideoWatermarkTextFile))
	}
	if next.LayoutMode == "independent" || (strings.TrimSpace(next.LogoURL) == "" && strings.TrimSpace(next.Text) == "") || next.CombinedFile != "" {
		paths = append(paths, filepath.Join(root, VideoWatermarkCombinedFile))
	}

	var cleanupErrors []error
	for _, path := range paths {
		if used[path] {
			continue
		}
		if err := os.Remove(path); err != nil && !os.IsNotExist(err) {
			cleanupErrors = append(cleanupErrors, fmt.Errorf("remove watermark asset %q: %w", path, err))
		}
	}
	if nextLogo != "" {
		used[nextLogo] = true
	}
	// Uploads and renders are written to disk as soon as the admin picks a
	// logo or saves a draft, before the manifest is committed. Anything left
	// in the directory that the committed config no longer references is an
	// orphan (removed logo, replaced draft render) and must not linger.
	entries, err := os.ReadDir(root)
	if err != nil && !os.IsNotExist(err) {
		cleanupErrors = append(cleanupErrors, fmt.Errorf("read watermark directory: %w", err))
	}
	for _, entry := range entries {
		if entry.IsDir() {
			continue
		}
		name := entry.Name()
		isLogoUpload := strings.HasPrefix(name, "logo_") && videoWatermarkLogoAssetPath(root, "/uploads/videos/watermark/"+name) != ""
		if !isLogoUpload && !operation_setting.IsVideoWatermarkRenderFile(name) {
			continue
		}
		path := filepath.Join(root, name)
		if used[path] {
			continue
		}
		if err := os.Remove(path); err != nil && !os.IsNotExist(err) {
			cleanupErrors = append(cleanupErrors, fmt.Errorf("remove watermark asset %q: %w", path, err))
		}
	}
	return errors.Join(cleanupErrors...)
}

func videoWatermarkLogoAssetPath(root, rawURL string) string {
	const assetPrefix = "/uploads/videos/watermark/"
	if !strings.HasPrefix(rawURL, assetPrefix) {
		return ""
	}
	name := strings.TrimPrefix(rawURL, assetPrefix)
	if name == "" || filepath.Base(name) != name || strings.ContainsAny(name, `/\\`) ||
		strings.Contains(name, "..") || !strings.HasPrefix(name, "logo_") {
		return ""
	}
	switch strings.ToLower(filepath.Ext(name)) {
	case ".png", ".jpg", ".jpeg", ".webp", ".gif":
		return filepath.Join(root, name)
	default:
		return ""
	}
}

// ApplyVideoWatermarkToFile burns the configured watermark stamp(s) into videoPath
// in place using FFmpeg. If watermarking is disabled, exempt, or FFmpeg is unavailable,
// it leaves the video untouched and logs cleanly rather than failing generation.
func ApplyVideoWatermarkToFile(ctx context.Context, videoPath string, userID int, modelName string) error {
	if !ShouldApplyVideoWatermark(userID, modelName) {
		return nil
	}
	ffmpegBin := FindFFmpeg()
	if ffmpegBin == "" {
		common.SysLog("video watermark skipped: ffmpeg not found in PATH or local bin directories")
		return nil
	}
	cfg := operation_setting.GetVideoWatermarkConfig()
	layers := resolveWatermarkLayers(cfg)
	if len(layers) == 0 {
		return nil
	}

	videoW, videoH, probed := probeVideoDimensions(ctx, videoPath)
	if !probed {
		// An unreadable/partial file would make FFmpeg fail with a demuxer error.
		// Skip the cosmetic watermark instead of failing the whole generation.
		common.SysLog(fmt.Sprintf("video watermark skipped: cannot probe video dimensions for %s", videoPath))
		return nil
	}
	args := []string{"-y", "-i", videoPath}
	var filterParts []string
	lastLabel := "[0:v]"
	inputIdx := 1

	for _, layer := range layers {
		sw, sh, ok := readPNGDimensions(layer.path)
		if !ok {
			continue
		}
		outW, outH, posX, posY := computeOverlayPlacement(videoW, videoH, sw, sh, layer.widthPct, layer.centerX, layer.centerY)
		args = append(args, "-i", layer.path)
		scaled := fmt.Sprintf("[wm%d]", inputIdx)
		nextOut := fmt.Sprintf("[v%d]", inputIdx)
		filterParts = append(filterParts,
			fmt.Sprintf("[%d:v]scale=%d:%d:flags=lanczos%s", inputIdx, outW, outH, scaled),
			fmt.Sprintf("%s%soverlay=%d:%d:format=auto%s", lastLabel, scaled, posX, posY, nextOut),
		)
		lastLabel = nextOut
		inputIdx++
	}
	if len(filterParts) == 0 {
		return nil
	}

	tmpOut := videoPath + ".wm.mp4"
	args = append(args,
		"-filter_complex", strings.Join(filterParts, ";"),
		"-map", lastLabel,
		"-map", "0:a?",
		"-c:v", "libx264",
		"-preset", "veryfast",
		"-crf", "20",
		"-pix_fmt", "yuv420p",
		"-c:a", "copy",
		"-movflags", "+faststart",
		tmpOut,
	)

	ffCtx, cancel := context.WithTimeout(ctx, 3*time.Minute)
	defer cancel()
	cmd := exec.CommandContext(ffCtx, ffmpegBin, args...)
	output, runErr := cmd.CombinedOutput()
	if runErr != nil {
		_ = os.Remove(tmpOut)
		msg := strings.TrimSpace(string(output))
		if len(msg) > 400 {
			msg = msg[len(msg)-400:]
		}
		common.SysError(fmt.Sprintf("video watermark ffmpeg failed for %s: %v (%s)", videoPath, runErr, msg))
		return runErr
	}

	if fi, statErr := os.Stat(tmpOut); statErr != nil || fi.Size() == 0 {
		_ = os.Remove(tmpOut)
		return fmt.Errorf("watermarked output is empty")
	}
	if renameErr := os.Rename(tmpOut, videoPath); renameErr != nil {
		// Cross-device or Windows lock fallback: remove target then rename.
		_ = os.Remove(videoPath)
		if err2 := os.Rename(tmpOut, videoPath); err2 != nil {
			_ = os.Remove(tmpOut)
			return err2
		}
	}
	return nil
}

// WatermarkedProxyCachePath returns a deterministic cache path for a watermarked
// proxied video so repeat Range requests stream immediately without re-encoding.
func WatermarkedProxyCachePath(taskID string) string {
	cfgRaw := operation_setting.GetVideoStorageSetting().WatermarkConfig
	sum := sha256.Sum256([]byte(taskID + "|" + cfgRaw))
	return filepath.Join("uploads", "media_cache", "wm_"+hex.EncodeToString(sum[:12])+".mp4")
}
