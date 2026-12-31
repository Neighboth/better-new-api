package common

import "github.com/QuantumNous/new-api/relaykit/types"

// RelayFormatDeepgramNative identifies the host-owned transparent Deepgram
// HTTP/WebSocket transport. It is intentionally not added to relaykit: the
// native DTO and lifecycle depend on host billing, proxy and HTTP utilities.
const RelayFormatDeepgramNative types.RelayFormat = "deepgram-native"
