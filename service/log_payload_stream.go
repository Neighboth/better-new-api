package service

import (
	"bytes"
	"encoding/base64"
	"fmt"
	"io"
	"sort"
	"strings"

	"github.com/QuantumNous/new-api/common"
)

type logPayloadAudioChunks struct {
	data     bytes.Buffer
	declared string
	failed   bool
	complete bool
}

// Only protocol audio deltas are joined. Arbitrary base64 values and missing
// chunks are never inferred from transcripts, IDs or later provider requests.
type logPayloadStreamAudio struct {
	capture  *RelayLogPayloadCapture
	streams  map[string]*logPayloadAudioChunks
	bytes    int64
	complete bool
	failed   bool
}

func (audio *logPayloadStreamAudio) captureEvent(value interface{}) {
	object, ok := value.(map[string]interface{})
	if !ok {
		return
	}
	if choices, ok := object["choices"].([]interface{}); ok {
		for _, item := range choices {
			choice, ok := item.(map[string]interface{})
			if !ok {
				continue
			}
			key := fmt.Sprintf("chat:%v", choice["index"])
			delta, _ := choice["delta"].(map[string]interface{})
			output, _ := delta["audio"].(map[string]interface{})
			if chunk, ok := output["data"].(string); ok {
				format, _ := output["format"].(string)
				audio.append(key, chunk, format)
				// Remove raw chunks before generic media capture and serialization.
				delete(output, "data")
			}
			if reason, _ := choice["finish_reason"].(string); reason == "stop" {
				if stream := audio.streams[key]; stream != nil {
					stream.complete = true
				}
			}
		}
	}
	typ, _ := object["type"].(string)
	key := fmt.Sprintf("responses:%v:%v", object["output_index"], object["content_index"])
	if typ == "response.audio.delta" || typ == "response.output_audio.delta" {
		if chunk, ok := object["delta"].(string); ok {
			format, _ := object["format"].(string)
			audio.append(key, chunk, format)
			object["delta"] = "[retained stream audio]"
		}
	}
	if typ == "response.audio.done" || typ == "response.output_audio.done" {
		if stream := audio.streams[key]; stream != nil {
			stream.complete = true
		}
	}
}

func (audio *logPayloadStreamAudio) append(key, chunk, format string) {
	stream := audio.streams[key]
	if stream == nil {
		if len(audio.streams)+len(audio.capture.Media) >= logPayloadMediaMaxCount {
			audio.capture.notice("media_count_limit")
			return
		}
		stream = &logPayloadAudioChunks{}
		audio.streams[key] = stream
	}
	if info, ok := StudioReferenceFormats[format]; ok {
		stream.declared = info.MIME
	}
	if stream.failed {
		return
	}
	remaining := min(int64(LogPayloadAssetMaxBytes-stream.data.Len()), logPayloadMediaMaxBytes-audio.capture.mediaBytes-audio.bytes)
	data, err := io.ReadAll(io.LimitReader(base64.NewDecoder(base64.StdEncoding, strings.NewReader(chunk)), max(0, remaining)+1))
	if err != nil || int64(len(data)) > remaining {
		stream.failed = true
		audio.bytes -= int64(stream.data.Len())
		stream.data.Reset()
		if err != nil {
			audio.capture.notice("response_capture_failed")
		} else {
			audio.capture.notice("media_size_limit")
		}
		return
	}
	stream.data.Write(data)
	audio.bytes += int64(len(data))
}

func (audio *logPayloadStreamAudio) retain() {
	var request struct {
		Audio struct {
			Format string `json:"format"`
		} `json:"audio"`
	}
	_ = common.Unmarshal(audio.capture.Body, &request)
	keys := make([]string, 0, len(audio.streams))
	for key := range audio.streams {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	for _, key := range keys {
		stream := audio.streams[key]
		if audio.failed || (!audio.complete && !stream.complete) {
			audio.capture.notice("response_capture_failed")
			continue
		}
		if !stream.failed && stream.data.Len() > 0 {
			if info, ok := StudioReferenceFormats[request.Audio.Format]; ok && stream.declared == "" {
				stream.declared = info.MIME
			}
			audio.capture.addMedia(&stream.data, stream.declared, "streamed-output", "response", -1)
		}
	}
}
