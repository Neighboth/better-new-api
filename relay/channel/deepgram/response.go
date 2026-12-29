package deepgram

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"mime"
	"net/http"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	relayconstant "github.com/QuantumNous/new-api/relay/constant"
	"github.com/QuantumNous/new-api/relaykit/dto"
	"github.com/QuantumNous/new-api/relaykit/types"
	"github.com/QuantumNous/new-api/service"
	"github.com/gin-gonic/gin"
)

func (a *Adaptor) DoResponse(c *gin.Context, resp *http.Response, info *relaycommon.RelayInfo) (any, *types.NewAPIError) {
	if resp == nil || resp.Body == nil {
		return nil, invalidAudioResponse("missing response body")
	}
	defer service.CloseResponseBodyGracefully(resp)
	if info.RelayMode == relayconstant.RelayModeAudioSpeech {
		return a.speechResponse(c, resp, info)
	}
	if info.RelayMode != relayconstant.RelayModeAudioTranscription {
		return nil, invalidAudioResponse("unsupported response mode")
	}
	var result struct {
		Metadata struct {
			Duration *float64 `json:"duration"`
		} `json:"metadata"`
		Results *struct {
			Channels []struct {
				Language     string `json:"detected_language"`
				Alternatives []struct {
					Transcript *string          `json:"transcript"`
					Words      []map[string]any `json:"words"`
				} `json:"alternatives"`
			} `json:"channels"`
			Utterances []struct {
				Start      float64 `json:"start"`
				End        float64 `json:"end"`
				Transcript string  `json:"transcript"`
			} `json:"utterances"`
		} `json:"results"`
	}
	// Enrichment is JSON and may be sizeable; cap a malformed upstream response
	// without ever writing a partial transcript or billing a failed decode.
	const maxResponseBytes = 64 << 20
	data, err := io.ReadAll(io.LimitReader(resp.Body, maxResponseBytes+1))
	if err != nil || len(data) > maxResponseBytes || common.Unmarshal(data, &result) != nil || result.Results == nil || len(result.Results.Channels) == 0 {
		return nil, invalidAudioResponse("invalid transcription response")
	}
	if result.Metadata.Duration == nil || *result.Metadata.Duration < 0 {
		return nil, invalidAudioResponse("missing or invalid transcription duration")
	}
	var transcripts []string
	var words []map[string]any
	for _, ch := range result.Results.Channels {
		if len(ch.Alternatives) == 0 || ch.Alternatives[0].Transcript == nil {
			return nil, invalidAudioResponse("missing transcription alternative")
		}
		transcripts = append(transcripts, *ch.Alternatives[0].Transcript)
		words = append(words, ch.Alternatives[0].Words...)
	}
	text := strings.Join(transcripts, "\n")
	info.BillingDurationSeconds = *result.Metadata.Duration
	usage := &dto.Usage{}
	var clamp *common.QuotaClamp
	usage.PromptTokens, clamp = common.QuotaRoundChecked(math.Ceil(info.BillingDurationSeconds) / 60 * 1000)
	if clamp != nil {
		info.QuotaClamp = clamp
	}
	usage.PromptTokensDetails.AudioTokens = usage.PromptTokens
	usage.TotalTokens = usage.PromptTokens
	switch a.ResponseFormat {
	case "text":
		c.Data(resp.StatusCode, "text/plain; charset=utf-8", []byte(text))
	case "srt", "vtt":
		var subtitles strings.Builder
		separator, contentType := ",", "application/x-subrip; charset=utf-8"
		if a.ResponseFormat == "vtt" {
			subtitles.WriteString("WEBVTT\n\n")
			separator, contentType = ".", "text/vtt; charset=utf-8"
		}
		for i, utterance := range result.Results.Utterances {
			fmt.Fprintf(&subtitles, "%d\n%s --> %s\n%s\n\n", i+1, subtitleTime(utterance.Start, separator), subtitleTime(utterance.End, separator), utterance.Transcript)
		}
		c.Data(resp.StatusCode, contentType, []byte(subtitles.String()))
	case "verbose_json":
		// RawMessage preserves every enrichment field and number exactly.
		c.JSON(resp.StatusCode, gin.H{"task": "transcribe", "text": text, "language": result.Results.Channels[0].Language, "duration": info.BillingDurationSeconds, "words": words, "deepgram": json.RawMessage(data)})
	default:
		c.JSON(resp.StatusCode, gin.H{"text": text})
	}
	return usage, nil
}

func (a *Adaptor) speechResponse(c *gin.Context, resp *http.Response, info *relaycommon.RelayInfo) (any, *types.NewAPIError) {
	mediaType, _, err := mime.ParseMediaType(resp.Header.Get("Content-Type"))
	if err != nil || (!strings.HasPrefix(mediaType, "audio/") && mediaType != "application/octet-stream") {
		return nil, invalidAudioResponse("speech response is not audio")
	}
	const maxSpeechBytes = 64 << 20 // REST input is limited to 2,000 characters.
	data, err := io.ReadAll(io.LimitReader(resp.Body, maxSpeechBytes+1))
	if err != nil || len(data) == 0 || len(data) > maxSpeechBytes {
		return nil, invalidAudioResponse("empty, interrupted or oversized speech response")
	}
	encoding, container := a.query.Get("encoding"), a.query.Get("container")
	var duration float64
	if container == "none" {
		rate, err := strconv.Atoi(a.query.Get("sample_rate"))
		if err != nil || rate <= 0 {
			return nil, invalidAudioResponse("invalid raw speech sample rate")
		}
		width := 1
		if encoding == "linear16" {
			width = 2
		}
		if len(data)%width != 0 {
			return nil, invalidAudioResponse("incomplete raw speech sample")
		}
		duration = float64(len(data)) / float64(rate*width)
	} else {
		format := encoding
		if container == "wav" {
			format = "wav"
		}
		duration, err = common.GetAudioDuration(c.Request.Context(), bytes.NewReader(data), "."+format)
		if err != nil || duration <= 0 || math.IsNaN(duration) || math.IsInf(duration, 0) {
			return nil, invalidAudioResponse("invalid speech audio duration")
		}
	}
	info.BillingDurationSeconds = duration
	if request, ok := info.Request.(*dto.AudioRequest); ok {
		info.BillingCharacters = utf8.RuneCountInString(request.Input)
	}
	usage := &dto.Usage{PromptTokens: info.GetEstimatePromptTokens()}
	usage.PromptTokensDetails.TextTokens = usage.PromptTokens
	var clamp *common.QuotaClamp
	usage.CompletionTokens, clamp = common.QuotaRoundChecked(math.Ceil(duration) / 60 * 1000)
	if clamp != nil {
		info.QuotaClamp = clamp
	}
	usage.CompletionTokenDetails.AudioTokens = usage.CompletionTokens
	usage.TotalTokens = common.QuotaFromFloat(float64(usage.PromptTokens) + float64(usage.CompletionTokens))
	common.SetContextKey(c, constant.ContextKeyLocalCountTokens, true)
	service.IOCopyBytesGracefully(c, resp, data)
	return usage, nil
}

func invalidAudioResponse(message string) *types.NewAPIError {
	return types.NewErrorWithStatusCode(fmt.Errorf("invalid Deepgram response: %s", message), types.ErrorCodeBadResponse, http.StatusBadGateway)
}

func subtitleTime(seconds float64, separator string) string {
	if math.IsNaN(seconds) || seconds < 0 {
		seconds = 0
	}
	// Saturate before converting upstream-controlled timestamps to integers.
	seconds = math.Min(seconds, math.MaxInt32)
	millis := int64(math.Round(seconds * 1000))
	return fmt.Sprintf("%02d:%02d:%02d%s%03d", millis/3600000, millis/60000%60, millis/1000%60, separator, millis%1000)
}
