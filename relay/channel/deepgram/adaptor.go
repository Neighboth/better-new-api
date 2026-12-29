// Package deepgram adapts Deepgram's prerecorded STT and REST TTS APIs
// to the gateway's OpenAI-compatible relay pipeline.
package deepgram

import (
	"bytes"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/relay/channel"
	"github.com/QuantumNous/new-api/relay/channel/openai"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	relayconstant "github.com/QuantumNous/new-api/relay/constant"
	"github.com/QuantumNous/new-api/relaykit/dto"
	"github.com/gin-gonic/gin"
)

const ChannelName = "DeepGram"

var ModelList = []string{
	"nova-3", "nova-3-general", "nova-3-medical", "nova-2", "nova", "enhanced", "base",
	"whisper-large-v3", "whisper-large-v3-turbo",
	"aura-2-asteria-en", "aura-2-luna-en", "aura-2-stella-en", "aura-2-athena-en",
	"aura-2-hera-en", "aura-2-orion-en", "aura-2-arcas-en", "aura-2-perseus-en",
	"aura-2-angeles-en", "aura-2-thalia-en", "aura-2-helios-en",
	"aura-asteria-en", "aura-luna-en", "aura-stella-en",
}

// Only synchronous REST options are forwarded. Callback requests have a
// different result/accounting contract; streaming/agent options belong to WS.
const listenOptions = " language language_hint punctuate diarize diarize_model smart_format profanity_filter utterances utt_split paragraphs summarize detect_language encoding sample_rate channels multichannel custom_topic custom_topic_mode topics intents custom_intent custom_intent_mode sentiment redact redact_usage replace search keywords keyterm extra mip_opt_out tag dictation filler_words measurements numerals detect_entities version "
const speakOptions = " encoding sample_rate container bit_rate mip_opt_out tag speed "

type Adaptor struct {
	openai.Adaptor
	query url.Values
}

func (a *Adaptor) GetChannelName() string { return ChannelName }
func (a *Adaptor) GetModelList() []string { return ModelList }

func (a *Adaptor) GetRequestURL(info *relaycommon.RelayInfo) (string, error) {
	if info.ChannelMeta == nil {
		return "", fmt.Errorf("missing Deepgram channel")
	}
	base := strings.TrimRight(info.ChannelBaseUrl, "/")
	if base == "" {
		base = constant.GetChannelBaseURL(constant.ChannelTypeDeepGram)
	}
	base = strings.TrimSuffix(base, "/v1")
	var endpoint string
	switch info.RelayMode {
	case relayconstant.RelayModeAudioTranscription:
		endpoint = "listen"
	case relayconstant.RelayModeAudioSpeech:
		endpoint = "speak"
	default:
		return "", fmt.Errorf("unsupported Deepgram relay mode: %d", info.RelayMode)
	}
	target := base + "/v1/" + endpoint
	query, err := synchronousQuery(info)
	if err != nil {
		return "", err
	}
	for key, vals := range a.query {
		query[key] = append([]string(nil), vals...)
	}
	// Never permit a query or form field to bypass the routed/mapped model.
	query.Set("model", info.UpstreamModelName)
	if endpoint == "listen" && (a.ResponseFormat == "srt" || a.ResponseFormat == "vtt") {
		query.Set("utterances", "true")
	}
	if len(query) > 0 {
		target += "?" + query.Encode()
	}
	return target, nil
}

func (a *Adaptor) SetupRequestHeader(c *gin.Context, header *http.Header, info *relaycommon.RelayInfo) error {
	channel.SetupApiRequestHeader(info, c, header)
	header.Set("Authorization", "Token "+strings.TrimSpace(info.ApiKey))
	if info.RelayMode == relayconstant.RelayModeAudioTranscription {
		header.Set("Content-Type", "application/octet-stream")
	} else {
		header.Set("Content-Type", "application/json")
	}
	return nil
}

func (a *Adaptor) ConvertOpenAIRequest(c *gin.Context, info *relaycommon.RelayInfo, request *dto.GeneralOpenAIRequest) (any, error) {
	return nil, fmt.Errorf("Deepgram REST channels support audio transcription and speech, not chat")
}

func (a *Adaptor) ConvertAudioRequest(c *gin.Context, info *relaycommon.RelayInfo, request dto.AudioRequest) (io.Reader, error) {
	a.ResponseFormat = request.ResponseFormat
	query, err := synchronousQuery(info)
	if err != nil {
		return nil, err
	}
	a.query = query
	switch info.RelayMode {
	case relayconstant.RelayModeAudioTranscription:
		switch request.ResponseFormat {
		case "", "json", "text", "verbose_json", "srt", "vtt":
		default:
			return nil, fmt.Errorf("unsupported Deepgram transcription response format: %s", request.ResponseFormat)
		}
		form, err := common.ParseMultipartFormReusable(c)
		if err != nil {
			return nil, err
		}
		for _, field := range []string{"callback", "callback_method"} {
			if _, ok := form.Value[field]; ok {
				return nil, fmt.Errorf("Deepgram callbacks require an asynchronous relay")
			}
		}
		for key, values := range form.Value {
			if strings.Contains(listenOptions, " "+key+" ") {
				a.query[key] = append([]string(nil), values...)
			}
		}
		files := form.File["file"]
		if len(files) != 1 || files[0].Size == 0 {
			return nil, fmt.Errorf("exactly one nonempty audio file is required")
		}
		file, err := files[0].Open()
		if err != nil {
			return nil, err
		}
		defer file.Close()
		data, err := io.ReadAll(file)
		if err != nil {
			return nil, err
		}
		return bytes.NewReader(data), nil
	case relayconstant.RelayModeAudioSpeech:
		if err := a.configureSpeech(request); err != nil {
			return nil, err
		}
		data, err := common.Marshal(map[string]string{"text": request.Input})
		return bytes.NewReader(data), err
	default:
		return nil, fmt.Errorf("unsupported Deepgram audio mode: %d", info.RelayMode)
	}
}

// Override the embedded OpenAI dispatch: its receiver would otherwise call the
// OpenAI URL, headers and multipart transport rather than this adapter's REST API.
func (a *Adaptor) DoRequest(c *gin.Context, info *relaycommon.RelayInfo, body io.Reader) (any, error) {
	return channel.DoApiRequest(a, c, info, body)
}

func synchronousQuery(info *relaycommon.RelayInfo) (url.Values, error) {
	values := url.Values{}
	if idx := strings.Index(info.RequestURLPath, "?"); idx >= 0 {
		var err error
		values, err = url.ParseQuery(info.RequestURLPath[idx+1:])
		if err != nil {
			return nil, err
		}
	}
	if values.Has("callback") || values.Has("callback_method") {
		return nil, fmt.Errorf("Deepgram callbacks are not supported by the synchronous audio relay")
	}
	options := listenOptions
	if info.RelayMode == relayconstant.RelayModeAudioSpeech {
		options = speakOptions
	}
	for key := range values {
		if !strings.Contains(options, " "+key+" ") {
			delete(values, key)
		}
	}
	return values, nil
}
