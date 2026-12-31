package helper

import (
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"unicode/utf8"

	hostcommon "github.com/QuantumNous/new-api/common"
	hostdto "github.com/QuantumNous/new-api/dto"
	relayconstant "github.com/QuantumNous/new-api/relay/constant"
	"github.com/QuantumNous/new-api/relaykit/dto"
	"github.com/QuantumNous/new-api/relaykit/types"

	"github.com/gin-gonic/gin"
	"github.com/tidwall/gjson"
)

const (
	DeepgramNativeMaxTextBody   = 2 << 20
	DeepgramNativeMaxAudioBody  = 32 << 20
	DeepgramNativeMaxResponse   = 32 << 20
	DeepgramNativeMaxQueryBytes = 8 << 10
	DeepgramNativeMaxQueryKeys  = 64
	DeepgramNativeMaxQueryValue = 2 << 10
	DeepgramNativeMaxSpeakRunes = 2000
)

var deepgramNativeBlockedQueryKeys = map[string]struct{}{
	"callback":        {},
	"callback_method": {},
}

func ValidateDeepgramNativeRequest(c *gin.Context) (dto.Request, error) {
	request, err := validateDeepgramNativeRequest(c)
	if err != nil {
		return nil, types.NewErrorWithStatusCode(err, types.ErrorCodeInvalidRequest, http.StatusBadRequest, types.ErrOptionWithSkipRetry())
	}
	return request, nil
}

func validateDeepgramNativeRequest(c *gin.Context) (dto.Request, error) {
	path, ok := relayconstant.DeepgramNativeEndpoint(c.Request.URL.Path)
	if !ok {
		return nil, errors.New("unsupported Deepgram native path")
	}
	if err := ValidateDeepgramNativeQuery(c.Request.URL.Query()); err != nil {
		return nil, err
	}

	req := &hostdto.DeepgramNativeRequest{
		Model:        strings.TrimSpace(c.Query("model")),
		UpstreamPath: path,
	}
	if req.Model == "" {
		return nil, errors.New("model is required")
	}

	if c.Request.Method == http.MethodGet {
		req.WebSocket = true
		return req, nil
	}

	storage, err := hostcommon.GetBodyStorage(c)
	if err != nil {
		return nil, err
	}
	raw, err := storage.Bytes()
	if err != nil {
		return nil, err
	}
	if _, seekErr := storage.Seek(0, 0); seekErr != nil {
		return nil, seekErr
	}
	req.Raw = raw
	req.ContentType = c.GetHeader("Content-Type")

	switch path {
	case relayconstant.DeepgramNativeReadV1:
		if err := validateDeepgramNativeJSON(req, DeepgramNativeMaxTextBody); err != nil {
			return nil, err
		}
		text := gjson.GetBytes(raw, "text").String()
		if strings.TrimSpace(text) == "" && strings.TrimSpace(gjson.GetBytes(raw, "url").String()) == "" {
			return nil, errors.New("Deepgram Read requires a nonempty text or url field")
		}
		req.Text = text
	case relayconstant.DeepgramNativeSpeakV1, relayconstant.DeepgramNativeSpeakV2:
		if err := validateDeepgramNativeJSON(req, DeepgramNativeMaxTextBody); err != nil {
			return nil, err
		}
		text := gjson.GetBytes(raw, "text").String()
		if strings.TrimSpace(text) == "" {
			return nil, errors.New("Deepgram Speak requires a nonempty text field")
		}
		if utf8.RuneCountInString(text) > DeepgramNativeMaxSpeakRunes {
			return nil, fmt.Errorf("Deepgram Speak text exceeds %d characters", DeepgramNativeMaxSpeakRunes)
		}
		req.Text = text
	case relayconstant.DeepgramNativeListenV1, relayconstant.DeepgramNativeListenV2:
		if strings.HasPrefix(strings.ToLower(req.ContentType), "application/json") {
			if err := validateDeepgramNativeJSON(req, DeepgramNativeMaxTextBody); err != nil {
				return nil, err
			}
			if strings.TrimSpace(gjson.GetBytes(raw, "url").String()) == "" {
				return nil, errors.New("Deepgram Listen JSON requires a nonempty url field")
			}
			return req, nil
		}
		if len(raw) == 0 {
			return nil, errors.New("Deepgram Listen requires an audio body or JSON url")
		}
		if len(raw) > DeepgramNativeMaxAudioBody {
			return nil, fmt.Errorf("Deepgram audio body exceeds %d bytes", DeepgramNativeMaxAudioBody)
		}
		mediaType := strings.ToLower(strings.TrimSpace(strings.Split(req.ContentType, ";")[0]))
		if mediaType != "" && mediaType != "application/octet-stream" &&
			!strings.HasPrefix(mediaType, "audio/") && !strings.HasPrefix(mediaType, "video/") {
			return nil, errors.New("Deepgram Listen binary body requires an audio, video, or application/octet-stream content type")
		}
	default:
		return nil, errors.New("unsupported Deepgram native endpoint")
	}
	return req, nil
}

func validateDeepgramNativeJSON(req *hostdto.DeepgramNativeRequest, maxBytes int) error {
	if len(req.Raw) == 0 {
		return errors.New("request body is empty")
	}
	if len(req.Raw) > maxBytes {
		return fmt.Errorf("Deepgram JSON body exceeds %d bytes", maxBytes)
	}
	if !gjson.ValidBytes(req.Raw) {
		return errors.New("invalid JSON request body")
	}
	return nil
}

func ValidateDeepgramNativeQuery(query url.Values) error {
	if len(query) > DeepgramNativeMaxQueryKeys {
		return fmt.Errorf("Deepgram query contains more than %d parameters", DeepgramNativeMaxQueryKeys)
	}
	encoded := query.Encode()
	if len(encoded) > DeepgramNativeMaxQueryBytes {
		return fmt.Errorf("Deepgram query exceeds %d bytes", DeepgramNativeMaxQueryBytes)
	}
	for key, values := range query {
		if len(key) > 128 {
			return errors.New("Deepgram query parameter name is too long")
		}
		if _, blocked := deepgramNativeBlockedQueryKeys[strings.ToLower(key)]; blocked {
			return fmt.Errorf("Deepgram %s callbacks are not enabled by this gateway", key)
		}
		for _, value := range values {
			if len(value) > DeepgramNativeMaxQueryValue {
				return fmt.Errorf("Deepgram query parameter %s value is too long", key)
			}
		}
	}
	return nil
}

// BuildDeepgramNativeUpstreamQuery returns a copy of the client query with the
// gateway routing model removed/replaced and unsupported callback controls
// rejected. The mapped model is authoritative for Listen/Speak.
func BuildDeepgramNativeUpstreamQuery(c *gin.Context, upstreamPath, mappedModel string) (url.Values, error) {
	// Voice Agent is configured by the first Settings WebSocket message, not
	// by provider query parameters. The gateway model is routing/billing only.
	if upstreamPath == relayconstant.DeepgramNativeAgentV1 {
		return url.Values{}, nil
	}
	query := url.Values{}
	for key, values := range c.Request.URL.Query() {
		lower := strings.ToLower(key)
		if lower == "model" || lower == "async" {
			continue
		}
		if _, blocked := deepgramNativeBlockedQueryKeys[lower]; blocked {
			return nil, fmt.Errorf("Deepgram %s callbacks are not enabled by this gateway", key)
		}
		copied := append([]string(nil), values...)
		query[key] = copied
	}
	if err := ValidateDeepgramNativeQuery(query); err != nil {
		return nil, err
	}
	if upstreamPath != relayconstant.DeepgramNativeReadV1 {
		if strings.TrimSpace(mappedModel) == "" {
			return nil, errors.New("mapped Deepgram model is required")
		}
		query.Set("model", mappedModel)
	}
	return query, nil
}
