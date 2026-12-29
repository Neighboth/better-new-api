package deepgram

import (
	"fmt"
	"math"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/QuantumNous/new-api/relaykit/dto"
)

// configureSpeech resolves the OpenAI output format and native Deepgram options
// together, so the bytes returned and the duration used for billing agree.
func (a *Adaptor) configureSpeech(request dto.AudioRequest) error {
	if strings.TrimSpace(request.Input) == "" || utf8.RuneCountInString(request.Input) > 2000 {
		return fmt.Errorf("Deepgram speech input must contain 1 to 2000 characters")
	}
	if request.Instructions != "" || request.StreamFormat != "" {
		return fmt.Errorf("Deepgram REST does not support OpenAI speech instructions or stream_format")
	}
	for _, key := range []string{"encoding", "container", "sample_rate", "bit_rate", "speed"} {
		if a.query.Has(key) && (len(a.query[key]) != 1 || a.query.Get(key) == "") {
			return fmt.Errorf("Deepgram %s must have exactly one nonempty value", key)
		}
	}
	encoding, container := "", ""
	switch request.ResponseFormat {
	case "":
		encoding = a.query.Get("encoding")
		if encoding == "" {
			encoding = "mp3" // Preserve the OpenAI speech default.
		}
	case "mp3", "aac", "flac":
		encoding = request.ResponseFormat
	case "opus":
		encoding, container = "opus", "ogg"
	case "wav":
		encoding, container = "linear16", "wav"
	case "pcm":
		encoding, container = "linear16", "none"
	default:
		return fmt.Errorf("unsupported Deepgram speech response format: %s", request.ResponseFormat)
	}
	if explicit := a.query.Get("encoding"); explicit != "" && explicit != encoding {
		return fmt.Errorf("Deepgram encoding conflicts with response_format")
	}
	if explicit := a.query.Get("container"); container != "" && explicit != "" && explicit != container {
		return fmt.Errorf("Deepgram container conflicts with response_format")
	}
	a.query.Set("encoding", encoding)
	if container != "" {
		a.query.Set("container", container)
	}

	var sampleRates string
	switch encoding {
	case "linear16":
		sampleRates = " 8000 16000 24000 32000 48000 "
		if !a.query.Has("sample_rate") {
			a.query.Set("sample_rate", "24000")
		}
	case "mulaw", "alaw":
		sampleRates = " 8000 16000 "
		if !a.query.Has("sample_rate") {
			a.query.Set("sample_rate", "8000")
		}
	case "flac":
		sampleRates = " 8000 16000 22050 32000 48000 "
	case "mp3", "aac":
		sampleRates = " 22050 "
	case "opus":
		sampleRates = " 48000 "
		if !a.query.Has("container") {
			a.query.Set("container", "ogg")
		}
	default:
		return fmt.Errorf("unsupported Deepgram speech encoding: %s", encoding)
	}
	if rate := a.query.Get("sample_rate"); rate != "" && !strings.Contains(sampleRates, " "+rate+" ") {
		return fmt.Errorf("unsupported Deepgram sample_rate for %s", encoding)
	}
	container = a.query.Get("container")
	switch encoding {
	case "linear16", "mulaw", "alaw":
		if container == "" {
			a.query.Set("container", "wav")
		} else if container != "none" && container != "wav" {
			return fmt.Errorf("unsupported Deepgram container for %s", encoding)
		}
	case "opus":
		if container != "ogg" {
			return fmt.Errorf("Deepgram opus requires the ogg container")
		}
	default:
		if container != "" {
			return fmt.Errorf("Deepgram %s does not support a container option", encoding)
		}
	}
	if value := a.query.Get("bit_rate"); value != "" {
		bitRate, err := strconv.Atoi(value)
		valid := err == nil
		switch encoding {
		case "mp3":
			valid = valid && (bitRate == 32000 || bitRate == 48000)
		case "opus":
			valid = valid && bitRate >= 4000 && bitRate <= 650000
		case "aac":
			valid = valid && bitRate >= 4000 && bitRate <= 192000
		default:
			valid = false
		}
		if !valid {
			return fmt.Errorf("unsupported Deepgram bit_rate for %s", encoding)
		}
	}
	if request.Speed != nil {
		a.query.Set("speed", strconv.FormatFloat(*request.Speed, 'f', -1, 64))
	}
	if value := a.query.Get("speed"); value != "" {
		speed, err := strconv.ParseFloat(value, 64)
		if err != nil || math.IsNaN(speed) || math.IsInf(speed, 0) || speed <= 0 {
			return fmt.Errorf("invalid Deepgram speech speed")
		}
	}
	return nil
}
