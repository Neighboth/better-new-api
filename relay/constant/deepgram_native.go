package constant

import "strings"

const (
	DeepgramNativePrefix = "/deepgram"

	DeepgramNativeReadV1   = "/v1/read"
	DeepgramNativeListenV1 = "/v1/listen"
	DeepgramNativeListenV2 = "/v2/listen"
	DeepgramNativeSpeakV1  = "/v1/speak"
	DeepgramNativeSpeakV2  = "/v2/speak"
	DeepgramNativeAgentV1  = "/v1/agent/converse"
)

// DeepgramNativeEndpoint returns the upstream path for a gateway-native
// Deepgram route. The gateway mounts these routes under /deepgram so they do
// not collide with the existing OpenAI-compatible /v1/audio routes.
func DeepgramNativeEndpoint(requestPath string) (upstreamPath string, ok bool) {
	path := strings.TrimPrefix(requestPath, DeepgramNativePrefix)
	if path == requestPath || path == "" {
		return "", false
	}
	switch path {
	case DeepgramNativeReadV1,
		DeepgramNativeListenV1,
		DeepgramNativeListenV2,
		DeepgramNativeSpeakV1,
		DeepgramNativeSpeakV2,
		DeepgramNativeAgentV1:
		return path, true
	default:
		return "", false
	}
}

func IsDeepgramNativePath(requestPath string) bool {
	_, ok := DeepgramNativeEndpoint(requestPath)
	return ok
}
