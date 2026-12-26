package aepi

import "strings"

func lower(value string) string {
	return strings.ToLower(strings.TrimSpace(value))
}

// Model catalogue snapshot of GET /v1/models at https://videoapi.aerobox.eu.cc
// (fetched 2026-12-24). The upstream catalogue changes over time; keep these
// lists in sync when that endpoint changes. The provider has no generic
// "edit" operation: image editing is operation "image" with the photo in
// referenceImages, and video editing uses "create" with the clip in
// videoReferences on models that accept reference videos.

var VideoModels = []string{
	"kling-4.5-preview",
	"happywan-prime",
	"happywan",
	"magi-2",
	"seedance-2.5-flash",
	"kling-4.0",
	"seedance-2.5",
	"minimax-h3",
	"gemini-omni-flash",
	"seedance-2.0-fast",
	"seedance-2.0",
	"veo-3.1",
	"veo-3.1-fast",
	"seedance-2.6",
	"grok-imagine-video-1.5",
	"pixverse-v7",
	"muse-video",
}

var ImageModels = []string{
	"seedream-5.5",
	"nano-banana-2.1",
	"gpt-image-2.5-sunburst",
	"gpt-image-2.5-flare",
	"seedream-5.0-pro",
	"nano-banana-2-lite",
	"nano-banana-2",
	"nano-banana-pro",
	"nano-banana",
	"nano-banana-unlimited",
	"nano-banana-3",
	"seedream",
	"grok-imagine-image-2.0",
	"grok-imagine-image",
	"mai-image",
	"mai-image-flash",
	"muse-image",
	"qwen-image",
	"qwen-image-layered",
}

var UtilityModels = []string{
	"music",
	"rescale",
	"upscale",
	"image-upscale",
	"image_upscale",
	"dub",
	"lip_sync",
}

// videoReferenceModels lists the video models whose catalogue entry accepts
// reference videos (max_reference_videos > 0). Only these can honor a Studio
// video edit request by sending the clip as a videoReference.
var videoReferenceModels = map[string]bool{
	"seedance-2.0":       true,
	"seedance-2.0-fast":  true,
	"seedance-2.5":       true,
	"seedance-2.5-flash": true,
}

// SupportsVideoReferences reports whether the model accepts reference videos.
func SupportsVideoReferences(model string) bool {
	return videoReferenceModels[lower(model)]
}

var AllModels = append(append(append([]string{}, VideoModels...), ImageModels...), UtilityModels...)

func IsImageModel(model string) bool {
	model = lower(model)
	for _, m := range ImageModels {
		if m == model {
			return true
		}
	}
	return false
}

func IsVideoModel(model string) bool {
	model = lower(model)
	for _, m := range VideoModels {
		if m == model {
			return true
		}
	}
	return false
}
