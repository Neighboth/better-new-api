package service

import (
	"bytes"
	"context"
	"encoding/base64"
	"io"
	"mime"
	"mime/multipart"
	"net/http"
	"sort"
	"strings"
	"time"

	"github.com/QuantumNous/new-api/common"
)

const (
	LogPayloadRequestMaxBytes = 24 << 20
	LogPayloadTextMaxBytes    = 8 << 20
	LogPayloadAssetMaxBytes   = 8 << 20
	logPayloadMediaMaxBytes   = 16 << 20
	logPayloadMediaMaxCount   = 8
)

type LogPayloadMedia struct {
	ID           string `json:"id"`
	Direction    string `json:"direction"`
	MessageIndex int    `json:"message_index"`
	Kind         string `json:"kind"`
	Name         string `json:"name"`
	MIME         string `json:"mime"`
	Size         int64  `json:"size"`
	Status       string `json:"status"`
}

type logPayloadRemoteMedia struct {
	index int
	url   string
}

// RelayLogPayloadCapture owns an independent snapshot, never a relay body reader.
// Raw credentials and remote URLs are not serialized into the payload record.
type RelayLogPayloadCapture struct {
	VideoTaskID       string
	HiddenModelPrompt bool
	Body              []byte
	Media             []LogPayloadMedia
	Notices           []string
	requestID         string
	userID            int
	mediaBytes        int64
	remote            []logPayloadRemoteMedia
}

func (capture *RelayLogPayloadCapture) notice(value string) {
	for _, existing := range capture.Notices {
		if existing == value {
			return
		}
	}
	if len(capture.Notices) < 16 {
		capture.Notices = append(capture.Notices, value)
	}
}

func CaptureRelayLogRequest(requestID string, userID int, contentType string, body io.Reader) *RelayLogPayloadCapture {
	capture := &RelayLogPayloadCapture{requestID: requestID, userID: userID}
	if body == nil {
		return capture
	}
	mediaType, params, _ := mime.ParseMediaType(contentType)
	if strings.HasPrefix(mediaType, "multipart/") {
		capture.captureMultipart(body, params["boundary"])
		return capture
	}
	data, err := io.ReadAll(io.LimitReader(body, LogPayloadRequestMaxBytes+1))
	if err != nil {
		capture.notice("request_capture_failed")
		return capture
	}
	if len(data) > LogPayloadRequestMaxBytes {
		capture.notice("request_size_limit")
		return capture // Never parse an invalid JSON prefix as a complete history.
	}
	if strings.HasPrefix(mediaType, "audio/") || strings.HasPrefix(mediaType, "video/") || strings.HasPrefix(mediaType, "image/") {
		capture.addMedia(bytes.NewReader(data), mediaType, "input", "request", -1)
		return capture
	}
	var value interface{}
	if len(data) == 0 {
		return capture
	}
	if common.Unmarshal(data, &value) != nil {
		capture.notice("request_not_json")
		return capture
	}
	capture.captureJSONMedia(value, "request", -1, "", "")
	safe := sanitizePayloadJSONValue(value)
	encoded, err := common.Marshal(safe)
	if err != nil {
		capture.notice("request_capture_failed")
		return capture
	}
	if len(encoded) > LogPayloadTextMaxBytes {
		capture.notice("request_text_limit")
		return capture
	}
	if !bytes.Equal(data, encoded) {
		// Reformatting alone is not redaction.
		original, _ := common.Marshal(value)
		if !bytes.Equal(original, encoded) {
			capture.notice("content_redacted")
		}
	}
	capture.Body = encoded
	return capture
}

func (capture *RelayLogPayloadCapture) captureMultipart(body io.Reader, boundary string) {
	if boundary == "" {
		capture.notice("multipart_capture_failed")
		return
	}
	bounded := &io.LimitedReader{R: body, N: LogPayloadRequestMaxBytes + 1}
	reader := multipart.NewReader(bounded, boundary)
	fields := map[string]interface{}{}
	fieldBytes := 0
	for parts := 0; ; parts++ {
		if parts >= 64 {
			capture.notice("multipart_part_limit")
			break
		}
		part, err := reader.NextPart()
		if err == io.EOF {
			break
		}
		if err != nil {
			capture.notice("multipart_capture_failed")
			break
		}
		if part.FileName() != "" {
			capture.addMedia(part, part.Header.Get("Content-Type"), part.FileName(), "request", -1)
			continue
		}
		remaining := LogPayloadTextMaxBytes - fieldBytes
		value, err := io.ReadAll(io.LimitReader(part, int64(remaining)+1))
		if err != nil || len(value) > remaining {
			capture.notice("multipart_field_limit")
			continue
		}
		fieldBytes += len(value)
		name := part.FormName()
		if name == "" || len(name) > 128 {
			continue
		}
		if isPayloadCredentialKey(name) {
			fields[name] = "[redacted]"
			capture.notice("content_redacted")
			continue
		}
		var field interface{} = string(value)
		if name == "messages" || name == "input" || name == "contents" || name == "tools" {
			var decoded interface{}
			if common.Unmarshal(value, &decoded) == nil {
				field = decoded
			}
		}
		fields[name] = field
	}
	if bounded.N == 0 {
		capture.notice("request_size_limit")
	}
	capture.captureJSONMedia(fields, "request", -1, "", "")
	original, _ := common.Marshal(fields)
	safe, _ := common.Marshal(sanitizePayloadJSONValue(fields))
	if !bytes.Equal(original, safe) {
		capture.notice("content_redacted")
	}
	if len(safe) > LogPayloadTextMaxBytes {
		capture.notice("request_text_limit")
		return
	}
	capture.Body = safe
}

func (capture *RelayLogPayloadCapture) addMedia(reader io.Reader, declared, name, direction string, messageIndex int) string {
	if len(capture.Media) >= logPayloadMediaMaxCount {
		capture.notice("media_count_limit")
		return "[media omitted]"
	}
	asset := LogPayloadMedia{ID: strings.ReplaceAll(common.GetUUID(), "-", ""), Direction: direction, MessageIndex: messageIndex, Kind: "file", Name: safePayloadMediaName(name), Status: "unavailable"}
	limit := min(int64(LogPayloadAssetMaxBytes), logPayloadMediaMaxBytes-capture.mediaBytes)
	if limit <= 0 {
		capture.notice("media_size_limit")
		capture.Media = append(capture.Media, asset)
		return "[media omitted]"
	}
	data, err := io.ReadAll(io.LimitReader(reader, limit+1))
	if err != nil || int64(len(data)) > limit {
		capture.notice("media_size_limit")
	} else if contentType, kind := payloadMediaContentType(declared, data); contentType != "" {
		asset.MIME, asset.Kind, asset.Size = contentType, kind, int64(len(data))
		if writeLogPayloadMedia(capture.requestID, asset.ID, data) == nil {
			asset.Status = "retained"
			capture.mediaBytes += asset.Size
		} else {
			capture.notice("media_storage_failed")
		}
	} else {
		capture.notice("media_type_not_supported")
	}
	capture.Media = append(capture.Media, asset)
	return "[media:" + asset.ID + "]"
}

func (capture *RelayLogPayloadCapture) captureJSONMedia(value interface{}, direction string, messageIndex int, hint, declared string) {
	switch object := value.(type) {
	case []interface{}:
		for _, item := range object {
			capture.captureJSONMedia(item, direction, messageIndex, hint, declared)
		}
	case map[string]interface{}:
		if mediaType, ok := object["mime_type"].(string); ok {
			declared = mediaType
		}
		if mediaType, ok := object["mimeType"].(string); ok {
			declared = mediaType
		}
		if mediaType, ok := object["media_type"].(string); ok {
			declared = mediaType
		}
		if format, ok := object["format"].(string); ok {
			if info, exists := StudioReferenceFormats[format]; exists {
				declared = info.MIME
			}
		}
		if typ, ok := object["type"].(string); ok && (strings.Contains(typ, "image") || strings.Contains(typ, "video") || strings.Contains(typ, "audio") || strings.Contains(typ, "file") || typ == "document") {
			hint = typ
		}
		keys := make([]string, 0, len(object))
		for key := range object {
			keys = append(keys, key)
		}
		sort.Strings(keys)
		for _, key := range keys {
			if isPayloadCredentialKey(key) {
				continue
			}
			item := object[key]
			if key == "messages" || key == "input" || key == "contents" {
				if messages, ok := item.([]interface{}); ok {
					for i, message := range messages {
						capture.captureJSONMedia(message, direction, i, "", "")
					}
					continue
				}
			}
			nextHint := hint
			lowerKey := strings.ToLower(key)
			if strings.Contains(lowerKey, "image") || strings.Contains(lowerKey, "video") || strings.Contains(lowerKey, "audio") || lowerKey == "inlinedata" || lowerKey == "inline_data" {
				nextHint = lowerKey
			}
			if direction == "response" && key == "data" {
				nextHint = "image"
			}
			text, isString := item.(string)
			isBase64 := key == "b64_json" || key == "audio_base64" || key == "file_data" || (key == "data" && (hint != "" || declared != ""))
			isURL := strings.HasSuffix(lowerKey, "_url") || lowerKey == "fileuri" || lowerKey == "file_uri" || (key == "url" && (hint != "" || direction == "response"))
			if isString && (isBase64 || isURL || (nextHint != "" && strings.HasPrefix(text, "data:"))) {
				if strings.HasPrefix(text, "data:") {
					meta, encoded, ok := strings.Cut(strings.TrimPrefix(text, "data:"), ",")
					if ok && strings.HasSuffix(meta, ";base64") {
						object[key] = capture.addMedia(base64.NewDecoder(base64.StdEncoding, strings.NewReader(encoded)), strings.TrimSuffix(meta, ";base64"), "inline", direction, messageIndex)
					} else {
						object[key] = "[media omitted]"
						capture.notice("media_type_not_supported")
					}
				} else if isBase64 {
					object[key] = capture.addMedia(base64.NewDecoder(base64.StdEncoding, strings.NewReader(text)), declared, "inline", direction, messageIndex)
				} else {
					object[key] = capture.addRemote(text, nextHint, direction, messageIndex)
				}
				continue
			}
			capture.captureJSONMedia(item, direction, messageIndex, nextHint, declared)
		}
	}
}

func (capture *RelayLogPayloadCapture) addRemote(raw, hint, direction string, messageIndex int) string {
	if len(capture.Media) >= logPayloadMediaMaxCount {
		capture.notice("media_count_limit")
		return "[media omitted]"
	}
	kind := "file"
	for _, candidate := range []string{"image", "audio", "video"} {
		if strings.Contains(hint, candidate) {
			kind = candidate
		}
	}
	asset := LogPayloadMedia{ID: strings.ReplaceAll(common.GetUUID(), "-", ""), Direction: direction, MessageIndex: messageIndex, Kind: kind, Name: "media", Status: "unavailable"}
	capture.remote = append(capture.remote, logPayloadRemoteMedia{index: len(capture.Media), url: raw})
	capture.Media = append(capture.Media, asset)
	return "[media:" + asset.ID + "]"
}

func SaveCapturedRelayLogPayload(requestID, modelName string, capture *RelayLogPayloadCapture, response []byte, responseContentType string, responseTruncated bool, status int) {
	if capture == nil {
		capture = &RelayLogPayloadCapture{requestID: requestID}
	}
	if requestID == "" || capture.requestID != requestID {
		discardLogPayloadCapture(capture)
		return
	}
	if len(response) > maxCapturedPayloadBytes {
		response = response[:maxCapturedPayloadBytes]
		responseTruncated = true
	}
	if responseTruncated {
		capture.notice("response_size_limit")
	}
	mediaType, _, _ := mime.ParseMediaType(responseContentType)
	if strings.HasPrefix(mediaType, "audio/") || strings.HasPrefix(mediaType, "video/") || strings.HasPrefix(mediaType, "image/") || mediaType == "application/octet-stream" {
		if !responseTruncated {
			capture.addMedia(bytes.NewReader(response), mediaType, "output", "response", -1)
		}
		response = nil
	} else if responseTruncated {
		// A JSON/SSE prefix is not a complete provider response. In particular,
		// truncated base64 and split credential fields cannot be safely decoded.
		response = nil
	} else if mediaType == "text/event-stream" || bytes.HasPrefix(bytes.TrimSpace(response), []byte("data:")) || bytes.HasPrefix(bytes.TrimSpace(response), []byte("event:")) {
		var safe strings.Builder
		audio := logPayloadStreamAudio{capture: capture, streams: map[string]*logPayloadAudioChunks{}}
		for _, line := range strings.Split(string(response), "\n") {
			line = strings.TrimSpace(line)
			if !strings.HasPrefix(line, "data:") {
				continue
			}
			data := strings.TrimSpace(strings.TrimPrefix(line, "data:"))
			if data == "[DONE]" {
				audio.complete = true
				safe.WriteString("data: [DONE]\n\n")
				continue
			}
			var value interface{}
			if common.UnmarshalJsonStr(data, &value) != nil {
				audio.failed = true
				capture.notice("response_capture_failed")
				continue
			}
			audio.captureEvent(value)
			capture.captureJSONMedia(value, "response", -1, "", "")
			original, _ := common.Marshal(value)
			encoded, _ := common.Marshal(sanitizePayloadJSONValue(value))
			if !bytes.Equal(original, encoded) {
				capture.notice("content_redacted")
			}
			safe.WriteString("data: ")
			safe.Write(encoded)
			safe.WriteString("\n\n")
		}
		audio.retain()
		response = []byte(safe.String())
	} else {
		var value interface{}
		if common.Unmarshal(response, &value) == nil {
			capture.captureJSONMedia(value, "response", -1, "", "")
			original, _ := common.Marshal(value)
			response, _ = common.Marshal(sanitizePayloadJSONValue(value))
			if !bytes.Equal(original, response) {
				capture.notice("content_redacted")
			}
		} else if string(response) != sanitizePayloadText(string(response)) {
			capture.notice("content_redacted")
		}
	}
	// Fetch snapshots only in the bounded persistence worker, not on the relay
	// critical path. Shared strict fetch enforces public DNS pinning and 429s.
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	for _, pending := range capture.remote {
		asset := &capture.Media[pending.index]
		reader, declared, err := openOwnedPayloadMedia(capture.userID, pending.url)
		if err != nil {
			capture.notice("media_unavailable")
			continue
		}
		if reader == nil {
			res, fetchErr := FetchStudioReference(ctx, pending.url)
			if fetchErr != nil {
				capture.notice("media_unavailable")
				continue
			}
			if res.StatusCode != http.StatusOK {
				res.Body.Close()
				capture.notice("media_unavailable")
				continue
			}
			reader, declared = res.Body, res.Header.Get("Content-Type")
		}
		limit := min(int64(LogPayloadAssetMaxBytes), logPayloadMediaMaxBytes-capture.mediaBytes)
		data, readErr := io.ReadAll(io.LimitReader(reader, max(0, limit)+1))
		reader.Close()
		if readErr != nil || int64(len(data)) > limit {
			capture.notice("media_size_limit")
			continue
		}
		contentType, kind := payloadMediaContentType(declared, data)
		if contentType == "" {
			capture.notice("media_type_not_supported")
			continue
		}
		asset.MIME, asset.Kind, asset.Size = contentType, kind, int64(len(data))
		if writeLogPayloadMedia(requestID, asset.ID, data) != nil {
			capture.notice("media_storage_failed")
			continue
		}
		asset.Status = "retained"
		capture.mediaBytes += asset.Size
	}
	capture.remote = nil
	payload := buildRelayLogPayload(requestID, modelName, capture.Body, response, status)
	if payload == nil {
		payload = &StoredLogPayload{RequestID: requestID, Model: modelName, StatusCode: status, CapturedAt: time.Now().Unix()}
	}
	if strings.HasPrefix(payload.Response, "{") && strings.Contains(payload.Response, "[media:") {
		payload.Response = "[retained media]"
	}
	payload.Media, payload.Notices, payload.CaptureVersion = capture.Media, capture.Notices, 2
	if capture.HiddenModelPrompt {
		payload.SystemPrompt = RedactedFallbackMarker + "\n\n" + payload.SystemPrompt
	}
	payload.VideoTaskID = capture.VideoTaskID
	if !persistRelayLogPayload(payload) {
		discardLogPayloadCapture(capture)
	}
}
