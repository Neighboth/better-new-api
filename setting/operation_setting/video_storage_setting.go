package operation_setting

import (
	"fmt"
	"regexp"
	"strings"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/setting/config"
)

// VideoWatermarkConfig holds the administrator's custom video watermark design
// and exemption rules applied to generated Studio and Playground videos.
type VideoWatermarkConfig struct {
	LogoURL       string   `json:"logo_url"`
	LogoFile      string   `json:"logo_file,omitempty"`
	TextFile      string   `json:"text_file,omitempty"`
	CombinedFile  string   `json:"combined_file,omitempty"`
	LogoGrayscale bool     `json:"logo_grayscale"`
	LogoOpacity   float64  `json:"logo_opacity"`
	LogoScale     float64  `json:"logo_scale"`
	LogoRotation  float64  `json:"logo_rotation"`
	LogoX         float64  `json:"logo_x"`
	LogoY         float64  `json:"logo_y"`
	Text          string   `json:"text"`
	TextFontSize  int      `json:"text_font_size"`
	TextColor     string   `json:"text_color"`
	TextGrayscale bool     `json:"text_grayscale"`
	TextMonoShade string   `json:"text_mono_shade"`
	TextOpacity   float64  `json:"text_opacity"`
	TextRotation  float64  `json:"text_rotation"`
	TextX         float64  `json:"text_x"`
	TextY         float64  `json:"text_y"`
	TextShadow    bool     `json:"text_shadow"`
	LayoutMode    string   `json:"layout_mode"`
	GroupX        float64  `json:"group_x"`
	GroupY        float64  `json:"group_y"`
	GroupScale    float64  `json:"group_scale"`
	StampWidthPct float64  `json:"stamp_width_pct"`
	LogoWidthPct  float64  `json:"logo_width_pct"`
	TextWidthPct  float64  `json:"text_width_pct"`
	ExemptModels  []string `json:"exempt_models"`
	ExemptGroups  []string `json:"exempt_groups"`
	ExemptUsers   []int    `json:"exempt_users"`
}

var watermarkRenderName = regexp.MustCompile(`^stamp_(logo|text|combined)_[a-f0-9]{32}\.png$`)

// Render references are server-generated basenames, never arbitrary paths.
func IsVideoWatermarkRenderFile(name string) bool {
	return watermarkRenderName.MatchString(name)
}

func ValidateVideoWatermarkConfig(raw string) error {
	if strings.TrimSpace(raw) == "" {
		return nil
	}
	var cfg VideoWatermarkConfig
	if err := common.UnmarshalJsonStr(raw, &cfg); err != nil {
		return fmt.Errorf("invalid watermark configuration")
	}
	for _, name := range []string{cfg.LogoFile, cfg.TextFile, cfg.CombinedFile} {
		if name != "" && !IsVideoWatermarkRenderFile(name) {
			return fmt.Errorf("invalid watermark render reference")
		}
	}
	return nil
}

// VideoStorageSetting is the administrator configuration of the server-side
// video storage: how much each user may keep, how long it is retained, the
// expiry warning lead time, and optional generated video watermarking.
type VideoStorageSetting struct {
	// MaxVideoQuotaBytes caps the total size of stored videos per user.
	// Default: 1 GiB.
	MaxVideoQuotaBytes int64 `json:"max_video_quota_bytes"`
	// RetentionDays is how long one stored video lives after its creation.
	// Default: 30.
	RetentionDays int `json:"retention_days"`
	// ExpiryWarnDaysBefore is how many days before deletion the warning
	// mail is sent. Default: 3.
	ExpiryWarnDaysBefore int `json:"expiry_warn_days_before"`
	// MaxVideoAssetBytes caps the size of a single stored asset.
	// Default: 512 MiB.
	MaxVideoAssetBytes int64 `json:"max_video_asset_bytes"`
	// WatermarkEnabled turns on automatic FFmpeg video watermarking for
	// generated videos (Studio + Playground).
	WatermarkEnabled bool `json:"watermark_enabled"`
	// WatermarkConfig holds serialized VideoWatermarkConfig JSON.
	WatermarkConfig string `json:"watermark_config"`
}

var videoStorageSetting = VideoStorageSetting{
	MaxVideoQuotaBytes:   1 << 30,
	RetentionDays:        30,
	ExpiryWarnDaysBefore: 3,
	MaxVideoAssetBytes:   512 << 20,
	WatermarkEnabled:     false,
	WatermarkConfig:      "",
}

func init() {
	config.GlobalConfig.Register("video_storage_setting", &videoStorageSetting)
}

// GetVideoStorageSetting returns the current video storage configuration.
func GetVideoStorageSetting() *VideoStorageSetting {
	return &videoStorageSetting
}

// IsVideoWatermarkEnabled reports whether automatic video watermarking is enabled.
func IsVideoWatermarkEnabled() bool {
	return videoStorageSetting.WatermarkEnabled
}

// GetVideoWatermarkConfig parses the stored VideoWatermarkConfig with sane defaults.
func GetVideoWatermarkConfig() VideoWatermarkConfig {
	cfg := VideoWatermarkConfig{
		LogoOpacity:   0.85,
		LogoScale:     12,
		LogoX:         14,
		LogoY:         86,
		TextFontSize:  26,
		TextColor:     "#ffffff",
		TextMonoShade: "white",
		TextOpacity:   0.85,
		TextX:         84,
		TextY:         86,
		TextShadow:    true,
		LayoutMode:    "independent",
		GroupX:        86,
		GroupY:        88,
		GroupScale:    24,
	}
	raw := strings.TrimSpace(videoStorageSetting.WatermarkConfig)
	if raw != "" {
		_ = common.UnmarshalJsonStr(raw, &cfg)
	}
	return cfg
}

func (s *VideoStorageSetting) quotaBytes() int64 {
	if s.MaxVideoQuotaBytes > 0 {
		return s.MaxVideoQuotaBytes
	}
	return 1 << 30
}

// VideoStorageQuotaBytes returns the per-user video storage cap with a sane default.
func VideoStorageQuotaBytes() int64 {
	return videoStorageSetting.quotaBytes()
}

// VideoRetentionDays returns the retention with a sane default.
func VideoRetentionDays() int {
	if videoStorageSetting.RetentionDays > 0 {
		return videoStorageSetting.RetentionDays
	}
	return 30
}

// VideoExpiryWarnDaysBefore returns the warning lead time with a sane default.
func VideoExpiryWarnDaysBefore() int {
	if videoStorageSetting.ExpiryWarnDaysBefore > 0 {
		return videoStorageSetting.ExpiryWarnDaysBefore
	}
	return 3
}

// VideoAssetMaxBytes returns the single-asset cap with a sane default.
func VideoAssetMaxBytes() int64 {
	if videoStorageSetting.MaxVideoAssetBytes > 0 {
		return videoStorageSetting.MaxVideoAssetBytes
	}
	return 512 << 20
}
