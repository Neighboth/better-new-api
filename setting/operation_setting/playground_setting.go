package operation_setting

import (
	"fmt"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/QuantumNous/new-api/setting/config"
)

// MediaModelConstraint is one conditional option rule for a model.
//
// All non-empty match dimensions must hold (AND). Effects apply on top of
// the model's own option lists; multiple matching rules all apply, and a
// later rule overrides an earlier one per field. The zero value of an effect
// means "no effect" - with one exception: MaxReferenceImages -1 disables
// reference images for the matching combination.
type MediaModelConstraint struct {
	// Match conditions (empty = any value matches).
	Durations []int    `json:"durations,omitempty"`
	Qualities []string `json:"qualities,omitempty"`
	Ratios    []string `json:"ratios,omitempty"`
	// Minimum submitted reference counts; zero means no condition.
	MinImageReferences int `json:"min_image_references,omitempty"`
	MinAudioReferences int `json:"min_audio_references,omitempty"`
	MinVideoReferences int `json:"min_video_references,omitempty"`

	// Effects (empty / 0 = no effect).
	DurationsOnly []int    `json:"durations_only,omitempty"`
	QualitiesOnly []string `json:"qualities_only,omitempty"`
	RatiosOnly    []string `json:"ratios_only,omitempty"`
	// 0 = no override, -1 = references disabled, >=1 = cap override.
	MaxReferenceImages   int `json:"max_reference_images,omitempty"`
	MaxTotalReferences   int `json:"max_total_references,omitempty"`
	ReferenceImageWeight int `json:"reference_image_weight,omitempty"`
	ReferenceAudioWeight int `json:"reference_audio_weight,omitempty"`
	ReferenceVideoWeight int `json:"reference_video_weight,omitempty"`
	MaxPromptLength      int `json:"max_prompt_length,omitempty"`
	MaxAudioReferences   int `json:"max_audio_references,omitempty"`
	MaxVideoReferences   int `json:"max_video_references,omitempty"`
}

// MediaModel is one image or video model the administrator offers in the
// playground tools and in the studio.
//
// Every entry carries its own options: the quality levels of one model are not
// the quality levels of another one, and the durations, sizes and aspect
// ratios differ per model as well. The studio shows the option set of the
// model the user picked. Conditional rules in Constraints can narrow the
// offered durations, qualities, ratios and the reference-image cap for
// specific combinations (e.g. "15s: no 1080p", "10s: no reference images",
// "1080p: at most 2 references").
type MediaModel struct {
	CustomControls      []StudioCustomControl `json:"custom_controls,omitempty"`
	ReferenceFileLimits ReferenceFileLimits   `json:"reference_file_limits,omitempty"`
	Model               string                `json:"model"`
	DisplayName         string                `json:"display_name,omitempty"`
	Tag                 string                `json:"tag,omitempty"`
	Sizes               []string              `json:"sizes,omitempty"`
	Qualities           []string              `json:"qualities,omitempty"`
	Ratios              []string              `json:"ratios,omitempty"`
	Durations           []int                 `json:"durations,omitempty"`
	ReferenceImage      bool                  `json:"reference_image,omitempty"`
	// MaxReferenceImages caps reference images for this model (uploads and
	// web-search-discovered references combined). 0 = unset (clients treat it
	// as 5). Ignored when ReferenceImage is false.
	MaxReferenceImages int `json:"max_reference_images,omitempty"`
	// MaxTotalReferences is a shared weighted reference budget; 0 adds no combined cap.
	MaxTotalReferences int `json:"max_total_references,omitempty"`
	// Shared-budget cost per reference, default 1; bounded to 50 units.
	ReferenceImageWeight int `json:"reference_image_weight,omitempty"`
	ReferenceAudioWeight int `json:"reference_audio_weight,omitempty"`
	ReferenceVideoWeight int `json:"reference_video_weight,omitempty"`
	// MaxPromptLength is the maximum prompt length in Unicode characters; 0 uses the default.
	MaxPromptLength int `json:"max_prompt_length,omitempty"`
	// Constraints are conditional rules narrowing the options per selection.
	Constraints []MediaModelConstraint `json:"constraints,omitempty"`
	// EditMode: "" = no video editing, "supported" = may edit an input video,
	// "only" = requires an input video to edit and does not generate from
	// text/image alone.
	EditMode string `json:"edit_mode,omitempty"`
	// Audio reports whether the model generates an audio track with the video.
	Audio bool `json:"audio,omitempty"`
	// AudioReference: the model accepts audio reference clips/tracks.
	AudioReference     bool `json:"audio_reference,omitempty"`
	MaxAudioReferences int  `json:"max_audio_references,omitempty"`
	// VideoReference: the model accepts video reference clips.
	VideoReference     bool   `json:"video_reference,omitempty"`
	MaxVideoReferences int    `json:"max_video_references,omitempty"`
	DefaultSize        string `json:"default_size,omitempty"`
	DefaultQuality     string `json:"default_quality,omitempty"`
	DefaultRatio       string `json:"default_ratio,omitempty"`
	DefaultDuration    int    `json:"default_duration,omitempty"`
}

// StudioCustomControl maps an administrator-defined selection to one upstream
// field. Values come only from configuration, never arbitrary user JSON.
type StudioCustomControl struct {
	ID      string               `json:"id"`
	Label   string               `json:"label"`
	Target  string               `json:"target"` // body | header
	Name    string               `json:"name"`
	Options []StudioCustomOption `json:"options"`
}

type StudioCustomOption struct {
	Label string      `json:"label"`
	Value interface{} `json:"value"`
}

// Zero means the bounded legacy default, never unlimited. Format overrides
// use lowercase extensions without a dot and take precedence over kind limits.
type ReferenceFileLimits struct {
	ImageMaxMiB  int            `json:"image_max_mib,omitempty"`
	AudioMaxMiB  int            `json:"audio_max_mib,omitempty"`
	VideoMaxMiB  int            `json:"video_max_mib,omitempty"`
	FormatMaxMiB map[string]int `json:"format_max_mib,omitempty"`
	// AllowedFormats narrows every reference path to the listed lowercase
	// extensions. Empty means every supported format stays available.
	AllowedFormats []string `json:"allowed_formats,omitempty"`
}

// AllowsFormat reports whether the selected model accepts this reference
// extension. Extensions are case-insensitive and an optional leading dot is
// ignored. An empty allowlist preserves the historical behavior.
func (limits ReferenceFileLimits) AllowsFormat(format string) bool {
	if len(limits.AllowedFormats) == 0 {
		return true
	}
	format = strings.TrimPrefix(strings.ToLower(strings.TrimSpace(format)), ".")
	for _, allowed := range limits.AllowedFormats {
		if strings.TrimPrefix(strings.ToLower(strings.TrimSpace(allowed)), ".") == format {
			return true
		}
	}
	return false
}

// IsKnownStudioReferenceFormat reports whether the extension is one of the
// reference formats validated by the Studio pipeline.
func IsKnownStudioReferenceFormat(format string) bool {
	switch strings.TrimPrefix(strings.ToLower(strings.TrimSpace(format)), ".") {
	case "png", "jpg", "jpeg", "webp", "gif", "mp4", "webm", "mov", "mp3", "wav", "ogg", "m4a":
		return true
	default:
		return false
	}
}

// PlaygroundSetting is the administrator configuration of the playground and
// the studio: which media models the tools use, which options the UI offers
// and which web-search surfaces are enabled.
type PlaygroundSetting struct {
	// Web search toggles. The price of one search stays in the online search
	// setting, these switches only decide where the tool is offered.
	WebSearchPlaygroundEnabled bool `json:"web_search_playground_enabled"`
	WebSearchDiscordEnabled    bool `json:"web_search_discord_enabled"`
	WebSearchLiveEnabled       bool `json:"web_search_live_enabled"`
	WebSearchBlogEnabled       bool `json:"web_search_blog_enabled"`
	// StudioPromptSearchEnabled lets the Studio's prompt optimizer search the
	// web and the image index on every user prompt (it is a vision-capable
	// assistant: it can look up unknown brands, characters, objects and add
	// found images as reference images automatically).
	StudioPromptSearchEnabled bool `json:"web_search_studio_enabled"`

	// Image models of the playground tools and of the studio. Each entry has
	// its own sizes, qualities and defaults.
	ImageEnabled bool         `json:"image_enabled"`
	ImageModels  []MediaModel `json:"image_models"`

	// Video models of the playground tool and of the studio. Each entry has
	// its own durations, aspect ratios, qualities and reference image switch.
	VideoEnabled bool         `json:"video_enabled"`
	VideoModels  []MediaModel `json:"video_models"`

	// Studio page availability and defaults.
	StudioEnabled              bool   `json:"studio_enabled"`
	StudioDefaultModel         string `json:"studio_default_model"`
	StudioDiscordGateModels    string `json:"studio_discord_gate_models"`
	StudioDiscordGateRegex     string `json:"studio_discord_gate_regex"`
	StudioDiscordGateInviteURL string `json:"studio_discord_gate_invite_url"`
	StudioDiscordGateGuildID   string `json:"studio_discord_gate_guild_id"`

	// Playground model selector defaults and hidden models.
	PlaygroundDefaultModel string   `json:"playground_default_model"`
	PlaygroundHiddenModels []string `json:"playground_hidden_models"`

	// Prompt Optimizer settings for Studio / Video generations
	PromptOptimizerEnabled      bool   `json:"prompt_optimizer_enabled"`
	PromptOptimizerModel        string `json:"prompt_optimizer_model"`
	PromptOptimizerSystemPrompt string `json:"prompt_optimizer_system_prompt"`

	// Embedded pure-Go Wazero & multi-language Code Execution Sandbox limits
	CodeExecutionEnabled           bool    `json:"code_execution_enabled"`
	CodeExecUseServerIP            bool    `json:"code_exec_use_server_ip"`
	CodeExecSourceIPPool           string  `json:"code_exec_source_ip_pool"`
	CodeExecPerContainerSwapMB     int     `json:"code_exec_per_container_swap_mb"`
	CodeExecPerContainerRAMMB      int     `json:"code_exec_per_container_ram_mb"`
	CodeExecPerContainerStorageMB  int     `json:"code_exec_per_container_storage_mb"`
	CodeExecPerContainerCPUPercent int     `json:"code_exec_per_container_cpu_percent"`
	CodeExecTimeoutValue           int     `json:"code_exec_timeout_value"`
	CodeExecTimeoutUnit            string  `json:"code_exec_timeout_unit"`
	CodeExecUploadBandwidthValue   int     `json:"code_exec_upload_bandwidth_value"`
	CodeExecUploadBandwidthUnit    string  `json:"code_exec_upload_bandwidth_unit"`
	CodeExecDownloadBandwidthValue int     `json:"code_exec_download_bandwidth_value"`
	CodeExecDownloadBandwidthUnit  string  `json:"code_exec_download_bandwidth_unit"`
	CodeExecGlobalMaxRAMMB         int     `json:"code_exec_global_max_ram_mb"`
	CodeExecGlobalMaxStorageMB     int     `json:"code_exec_global_max_storage_mb"`
	CodeExecGlobalMaxCPUPercent    int     `json:"code_exec_global_max_cpu_percent"`
	PlaygroundDownloadsMaxGlobalGB float64 `json:"playground_downloads_max_global_gb"`
	PlaygroundDownloadsRetentionHr int     `json:"playground_downloads_retention_hours"`

	// ── Legacy single-model fields ──────────────────────────────────────────
	// They are kept so an installation that configured the studio before the
	// per-model options existed keeps working: when the model lists are empty
	// the runtime configuration is derived from these values.
	ImageModel          string `json:"image_model"`
	ImageSizes          string `json:"image_sizes"`
	ImageDefaultSize    string `json:"image_default_size"`
	ImageQualities      string `json:"image_qualities"`
	ImageDefaultQuality string `json:"image_default_quality"`
	ImageDefaultCount   int    `json:"image_default_count"`

	VideoModel           string `json:"video_model"`
	VideoDurations       string `json:"video_durations"`
	VideoDefaultDuration int    `json:"video_default_duration"`
	VideoRatios          string `json:"video_ratios"`
	VideoDefaultRatio    string `json:"video_default_ratio"`
	VideoQualities       string `json:"video_qualities"`
	VideoDefaultQuality  string `json:"video_default_quality"`
	VideoReferenceImage  bool   `json:"video_reference_image"`
}

var playgroundSetting = PlaygroundSetting{
	WebSearchPlaygroundEnabled: false,
	WebSearchDiscordEnabled:    false,
	WebSearchLiveEnabled:       false,
	WebSearchBlogEnabled:       false,
	StudioPromptSearchEnabled:  false,

	ImageEnabled:        true,
	ImageModels:         []MediaModel{},
	ImageModel:          "",
	ImageSizes:          "1024x1024,1024x1792,1792x1024",
	ImageDefaultSize:    "1024x1024",
	ImageQualities:      "standard,hd",
	ImageDefaultQuality: "standard",
	ImageDefaultCount:   1,

	VideoEnabled:         false,
	VideoModels:          []MediaModel{},
	VideoModel:           "",
	VideoDurations:       "5,10",
	VideoDefaultDuration: 5,
	VideoRatios:          "16:9,9:16,1:1",
	VideoDefaultRatio:    "16:9",
	VideoQualities:       "standard,high",
	VideoDefaultQuality:  "standard",
	VideoReferenceImage:  true,

	StudioEnabled:      true,
	StudioDefaultModel: "",

	PlaygroundDefaultModel: "",
	PlaygroundHiddenModels: []string{},

	PromptOptimizerEnabled:      false,
	PromptOptimizerModel:        "",
	PromptOptimizerSystemPrompt: "You are a professional media generation prompt optimizer and copyright/safety enhancer. Rewrite the given prompt into safe, detailed, cinematic English that generative video and image AI models accept without copyright, trademark, or policy violations. STRICT COPYRIGHT & IP RULE: Never output copyrighted/trademarked characters, franchises, superhero names, studio logos, celebrity likenesses, or disguised visual proxies/costume-power combinations that evoke iconic copyrighted characters (e.g., red cape + blue suit + chest emblem + laser eyes evoking Superman, webbed spider costumes, lightsabers). Automatically transform any such references into 100% original, legally distinct character designs and attire while keeping the intended action and atmosphere. Describe camera movement, lighting, visual details, and style cleanly and vividly. CRITICAL REQUIREMENT: If the prompt contains any dialogue, spoken quotes, or speech lines, DO NOT translate the spoken dialogue; keep all spoken words/quotes exactly as written, in their original language. Output ONLY the optimized prompt text without any introductory text, explanation, or quotes around the prompt.",

	CodeExecutionEnabled:           true,
	CodeExecUseServerIP:            true,
	CodeExecPerContainerRAMMB:      256,
	CodeExecPerContainerStorageMB:  4096,
	CodeExecPerContainerCPUPercent: 50,
	CodeExecTimeoutValue:           30,
	CodeExecTimeoutUnit:            "seconds",
	CodeExecUploadBandwidthValue:   1024,
	CodeExecUploadBandwidthUnit:    "KiB/s",
	CodeExecDownloadBandwidthValue: 1024,
	CodeExecDownloadBandwidthUnit:  "KiB/s",
	CodeExecGlobalMaxRAMMB:         2048,
	CodeExecGlobalMaxStorageMB:     16384,
	CodeExecGlobalMaxCPUPercent:    80,
	PlaygroundDownloadsMaxGlobalGB: 20,
	PlaygroundDownloadsRetentionHr: 72,
}

// SandboxBandwidthBytesPerSecond validates before multiplying, including on
// 32-bit hosts. SI bit rates convert exactly to whole bytes per second.
func SandboxBandwidthBytesPerSecond(value int, unit string) (int64, error) {
	var multiplier int64
	switch unit {
	case "kbps":
		multiplier = 1000 / 8
	case "Mbps":
		multiplier = 1000000 / 8
	case "Gbps":
		multiplier = 1000000000 / 8
	case "kB/s":
		multiplier = 1000
	case "MB/s":
		multiplier = 1000000
	case "GB/s":
		multiplier = 1000000000
	case "KiB/s":
		multiplier = 1024
	case "MiB/s":
		multiplier = 1024 * 1024
	case "GiB/s":
		multiplier = 1 << 30
	default:
		return 0, fmt.Errorf("unsupported sandbox bandwidth unit")
	}
	if value < 1 || int64(value) > (1<<30)/multiplier || int64(value)*multiplier < 1024 {
		return 0, fmt.Errorf("sandbox bandwidth must be between 1 KiB/s and 1 GiB/s")
	}
	return int64(value) * multiplier, nil
}

// Invalid legacy/on-disk values must not disable enforcement.
func (s *PlaygroundSetting) CodeExecBandwidthLimits() (upload, download int64) {
	upload, err := SandboxBandwidthBytesPerSecond(s.CodeExecUploadBandwidthValue, s.CodeExecUploadBandwidthUnit)
	if err != nil {
		upload = 1024 * 1024
	}
	download, err = SandboxBandwidthBytesPerSecond(s.CodeExecDownloadBandwidthValue, s.CodeExecDownloadBandwidthUnit)
	if err != nil {
		download = 1024 * 1024
	}
	return upload, download
}

func (s *PlaygroundSetting) CodeExecTimeoutDuration() time.Duration {
	val := s.CodeExecTimeoutValue
	if val <= 0 {
		val = 30
	}
	var d time.Duration
	switch strings.ToLower(strings.TrimSpace(s.CodeExecTimeoutUnit)) {
	case "minutes", "minute", "min", "m":
		d = time.Duration(val) * time.Minute
	case "hours", "hour", "hr", "h":
		d = time.Duration(val) * time.Hour
	default:
		d = time.Duration(val) * time.Second
	}
	if d < 2*time.Second {
		return 2 * time.Second
	}
	if d > 24*time.Hour {
		return 24 * time.Hour
	}
	return d
}

func init() {
	config.GlobalConfig.Register("playground_setting", &playgroundSetting)
}

func GetPlaygroundSetting() *PlaygroundSetting {
	return &playgroundSetting
}

func CompileModelAccessRegex(pattern string) (*regexp.Regexp, error) {
	pattern = strings.TrimSpace(pattern)
	if pattern == "" {
		return nil, nil
	}
	if len(pattern) > 512 {
		return nil, fmt.Errorf("model access regex exceeds 512 bytes")
	}
	return regexp.Compile(pattern)
}

// splitList turns a comma separated setting value into a clean list.
func splitList(raw string) []string {
	parts := strings.FieldsFunc(raw, func(r rune) bool {
		return r == ',' || r == '\n' || r == ';'
	})
	out := make([]string, 0, len(parts))
	for _, part := range parts {
		if trimmed := strings.TrimSpace(part); trimmed != "" {
			out = append(out, trimmed)
		}
	}
	return out
}

// parseDurations reads the durations of a legacy setting value.
func parseDurations(raw string) []int {
	out := []int{}
	for _, part := range splitList(raw) {
		if value, err := strconv.Atoi(part); err == nil && value > 0 {
			out = append(out, value)
		}
	}
	sort.Ints(out)
	return out
}

// ImageModelOptions returns the image models the studio and the playground
// offer, together with the options of every model.
func (s *PlaygroundSetting) ImageModelOptions() []MediaModel {
	if len(s.ImageModels) > 0 {
		return s.ImageModels
	}
	if strings.TrimSpace(s.ImageModel) == "" {
		return []MediaModel{}
	}
	return []MediaModel{{
		Model:          strings.TrimSpace(s.ImageModel),
		Sizes:          splitList(s.ImageSizes),
		Qualities:      splitList(s.ImageQualities),
		DefaultSize:    s.ImageDefaultSize,
		DefaultQuality: s.ImageDefaultQuality,
	}}
}

// VideoModelOptions returns the video models with their own options.
func (s *PlaygroundSetting) VideoModelOptions() []MediaModel {
	if len(s.VideoModels) > 0 {
		return s.VideoModels
	}
	if strings.TrimSpace(s.VideoModel) == "" {
		return []MediaModel{}
	}
	return []MediaModel{{
		Model:          strings.TrimSpace(s.VideoModel),
		Durations:      parseDurations(s.VideoDurations),
		Ratios:         splitList(s.VideoRatios),
		Qualities:      splitList(s.VideoQualities),
		ReferenceImage: s.VideoReferenceImage,
		DefaultRatio:   s.VideoDefaultRatio,
		DefaultQuality: s.VideoDefaultQuality,
	}}
}

// VideoDurationRange returns the shortest and the longest duration of all
// configured video models. The studio offers exactly the durations of the
// selected model, so the range is only used by the tool schema and by older
// clients.
func (s *PlaygroundSetting) VideoDurationRange() (int, int) {
	minDuration, maxDuration := 0, 0
	for _, model := range s.VideoModelOptions() {
		for _, duration := range model.Durations {
			if duration <= 0 {
				continue
			}
			if minDuration == 0 || duration < minDuration {
				minDuration = duration
			}
			if duration > maxDuration {
				maxDuration = duration
			}
		}
	}
	if minDuration == 0 {
		minDuration = s.VideoDefaultDuration
	}
	if maxDuration == 0 {
		maxDuration = minDuration
	}
	return minDuration, maxDuration
}
