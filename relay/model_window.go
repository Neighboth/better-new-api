package relay

import (
	"encoding/json"
	"errors"
	"io"

	"github.com/QuantumNous/new-api/common"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	"github.com/QuantumNous/new-api/relay/helper"
	"github.com/QuantumNous/new-api/relaykit/dto"
	"github.com/QuantumNous/new-api/relaykit/types"
	"github.com/tidwall/sjson"
)

// Apply the reservation after conversion and channel overrides, including raw
// passthrough. Keep the original replay body intact for subsequent attempts.
func textRequestBody(info *relaycommon.RelayInfo, data []byte, original common.BodyStorage) (common.ReplayableBody, io.Closer, error) {
	if original != nil {
		if info.WindowOutputBudget == 0 && info.SelectedVariantName == "" {
			return common.NewReplayableBodyReader(original), io.NopCloser(nil), nil
		}
		var err error
		data, err = original.Bytes()
		if err != nil {
			return nil, nil, err
		}
		if info.SelectedVariantName != "" && info.RelayFormat != types.RelayFormatGemini {
			// Preserve provider extensions in passthrough while replacing only the
			// routing model. The immutable replay body is reused by later variants.
			data, err = sjson.SetBytes(data, "model", info.UpstreamModelName)
			if err != nil {
				return nil, nil, err
			}
		}
	}
	if info.WindowOutputBudget > 0 {
		capped, err := capWindowOutput(info, data)
		if err != nil {
			return nil, nil, err
		}
		data = capped
	}
	return relaycommon.NewOutboundJSONBody(data)
}

func capWindowOutput(info *relaycommon.RelayInfo, data []byte) ([]byte, error) {
	var body map[string]json.RawMessage
	if common.Unmarshal(data, &body) != nil || body == nil {
		return nil, errors.New("invalid text request for model quota")
	}
	fields := body
	var configKey string
	var caps, counts []string
	switch info.GetFinalRequestRelayFormat() {
	case types.RelayFormatOpenAI:
		caps = []string{"max_tokens", "max_completion_tokens"}
		if dto.IsOpenAIReasoningOModel(info.UpstreamModelName) || dto.IsOpenAIGPT5Model(info.UpstreamModelName) {
			caps[0], caps[1] = caps[1], caps[0]
		}
		counts = []string{"n", "best_of"}
	case types.RelayFormatClaude:
		caps = []string{"max_tokens", "max_tokens_to_sample"}
	case types.RelayFormatOpenAIResponses:
		caps = []string{"max_output_tokens"}
	case types.RelayFormatGemini:
		configKey = "generationConfig"
		caps = []string{"maxOutputTokens", "max_output_tokens"}
		counts = []string{"candidateCount", "candidate_count"}
		if body["generation_config"] != nil {
			if body[configKey] != nil {
				return nil, errors.New("ambiguous generation config")
			}
			configKey = "generation_config"
			caps[0], caps[1] = caps[1], caps[0]
		}
		fields = make(map[string]json.RawMessage)
		if raw := body[configKey]; raw != nil && (common.Unmarshal(raw, &fields) != nil || fields == nil) {
			return nil, errors.New("invalid generation config")
		}
	default:
		return nil, errors.New("unsupported output limit format")
	}
	choices := 1
	for _, key := range counts {
		if raw := fields[key]; raw != nil {
			var n int
			if common.Unmarshal(raw, &n) != nil || n < 1 || n > info.WindowOutputBudget {
				return nil, errors.New("invalid candidate count for model quota")
			}
			choices = max(choices, n)
		}
	}
	limit := min(helper.MaxTokensLimit, info.WindowOutputBudget/choices)
	encoded, err := common.Marshal(limit)
	if err != nil {
		return nil, err
	}
	found := false
	for _, key := range caps {
		if raw := fields[key]; raw != nil {
			var requested *uint
			if common.Unmarshal(raw, &requested) != nil {
				return nil, errors.New("invalid output token limit")
			}
			if requested == nil {
				delete(fields, key)
				continue
			}
			found = true
			if *requested > uint(limit) {
				fields[key] = encoded
			}
		}
	}
	if !found {
		fields[caps[0]] = encoded
	}
	if configKey != "" {
		body[configKey], err = common.Marshal(fields)
		if err != nil {
			return nil, err
		}
	}
	return common.Marshal(body)
}
