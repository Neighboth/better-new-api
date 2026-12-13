package service

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/QuantumNous/new-api/setting/operation_setting"
)

const StudioReferenceMaxMiB = 256

var studioReferenceHTTPClient = newStudioReferenceHTTPClient()
var studioReferenceFetchSlots = make(chan struct{}, 8)
var studioReferenceCooldowns = struct {
	sync.Mutex
	hosts map[string]time.Time
}{hosts: make(map[string]time.Time)}

type studioReferenceBody struct {
	io.ReadCloser
	once sync.Once
}

func (b *studioReferenceBody) Close() error {
	err := b.ReadCloser.Close()
	b.once.Do(func() { <-studioReferenceFetchSlots })
	return err
}

func newStudioReferenceHTTPClient() *http.Client {
	client := newWebpageRenderHTTPClient()
	client.Timeout = 30 * time.Second
	client.CheckRedirect = func(req *http.Request, via []*http.Request) error {
		if len(via) >= 3 {
			return fmt.Errorf("too many reference redirects")
		}
		studioReferenceCooldowns.Lock()
		deadline := studioReferenceCooldowns.hosts[strings.ToLower(req.URL.Hostname())]
		studioReferenceCooldowns.Unlock()
		if deadline.After(time.Now()) {
			return fmt.Errorf("Studio reference redirect host is on rate limit cooldown")
		}
		return validateWebpageRenderURL(req.URL.String())
	}
	return client
}

type StudioReferenceFormat struct{ MIME, Kind string }

var StudioReferenceFormats = map[string]StudioReferenceFormat{
	"png": {"image/png", "image"}, "jpg": {"image/jpeg", "image"}, "jpeg": {"image/jpeg", "image"},
	"webp": {"image/webp", "image"}, "gif": {"image/gif", "image"},
	"mp4": {"video/mp4", "video"}, "webm": {"video/webm", "video"}, "mov": {"video/quicktime", "video"},
	"mp3": {"audio/mpeg", "audio"}, "wav": {"audio/wav", "audio"}, "ogg": {"audio/ogg", "audio"}, "m4a": {"audio/mp4", "audio"},
}

func StudioReferenceLimitBytes(limits operation_setting.ReferenceFileLimits, format string) (int64, error) {
	format = strings.TrimPrefix(strings.ToLower(format), ".")
	info, ok := StudioReferenceFormats[format]
	if !ok {
		return 0, fmt.Errorf("unsupported Studio reference format")
	}
	value := map[string]int{"image": limits.ImageMaxMiB, "audio": limits.AudioMaxMiB, "video": limits.VideoMaxMiB}[info.Kind]
	if override, ok := limits.FormatMaxMiB[format]; ok && override != 0 {
		value = override
	}
	if value == 0 {
		value = 8
	}
	if value < 1 || value > StudioReferenceMaxMiB {
		return 0, fmt.Errorf("Studio reference limit must be between 1 and 256 MiB")
	}
	return int64(value) << 20, nil
}

func StudioReferenceContentMatches(format string, data []byte) bool {
	format = strings.TrimPrefix(strings.ToLower(format), ".")
	switch format {
	case "mp4", "mov", "m4a":
		return len(data) >= 12 && bytes.Equal(data[4:8], []byte("ftyp"))
	case "wav":
		return len(data) >= 12 && bytes.Equal(data[:4], []byte("RIFF")) && bytes.Equal(data[8:12], []byte("WAVE"))
	case "ogg":
		return len(data) >= 5 && bytes.Equal(data[:5], []byte("OggS\x00"))
	default:
		info, ok := StudioReferenceFormats[format]
		return ok && http.DetectContentType(data) == info.MIME
	}
}

// Always public-only and DNS-pinned, regardless of provider proxy/TLS overrides.
// No cookies, authorization, automatic retry or identity rotation is used.
func FetchStudioReference(ctx context.Context, rawURL string) (*http.Response, error) {
	if err := validateWebpageRenderURL(rawURL); err != nil {
		return nil, fmt.Errorf("Studio reference URL is not allowed")
	}
	u, _ := url.Parse(rawURL)
	now := time.Now()
	studioReferenceCooldowns.Lock()
	for host, deadline := range studioReferenceCooldowns.hosts {
		if !deadline.After(now) {
			delete(studioReferenceCooldowns.hosts, host)
		}
	}
	deadline := studioReferenceCooldowns.hosts[strings.ToLower(u.Hostname())]
	full := len(studioReferenceCooldowns.hosts) >= 1024
	studioReferenceCooldowns.Unlock()
	if deadline.After(now) {
		remaining := deadline.Sub(now)
		seconds := int64(remaining / time.Second)
		if remaining%time.Second != 0 {
			seconds++
		}
		return &http.Response{StatusCode: http.StatusTooManyRequests, Header: http.Header{"Retry-After": {strconv.FormatInt(seconds, 10)}}, Body: io.NopCloser(strings.NewReader(""))}, nil
	}
	if full {
		return nil, fmt.Errorf("Studio reference cooldown capacity is busy")
	}
	select {
	case studioReferenceFetchSlots <- struct{}{}:
	default:
		return nil, fmt.Errorf("Studio reference fetch capacity is busy")
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		<-studioReferenceFetchSlots
		return nil, fmt.Errorf("invalid Studio reference URL")
	}
	response, err := studioReferenceHTTPClient.Do(req)
	if err != nil {
		<-studioReferenceFetchSlots
		return nil, err
	}
	response.Body = &studioReferenceBody{ReadCloser: response.Body}
	if response.StatusCode == http.StatusTooManyRequests {
		now = time.Now()
		deadline := now.Add(retryAfterCooldown(response.Header.Get("Retry-After"), now))
		// Do not shorten long provider cooldowns to the relay's one-day cache cap.
		value := strings.TrimSpace(response.Header.Get("Retry-After"))
		if value != "" && strings.IndexFunc(value, func(r rune) bool { return r < '0' || r > '9' }) == -1 {
			seconds, err := strconv.ParseUint(value, 10, 64)
			maximum := uint64((1<<63 - 1) / int64(time.Second))
			if err != nil || seconds > maximum {
				seconds = maximum
			}
			if seconds == 0 {
				seconds = 1
			}
			deadline = now.Add(time.Duration(seconds) * time.Second)
		} else if parsed, err := http.ParseTime(response.Header.Get("Retry-After")); err == nil && parsed.After(deadline) {
			deadline = parsed
		}
		studioReferenceCooldowns.Lock()
		for _, host := range []string{u.Hostname(), response.Request.URL.Hostname()} {
			key := strings.ToLower(host)
			previous, exists := studioReferenceCooldowns.hosts[key]
			if deadline.After(previous) && (exists || len(studioReferenceCooldowns.hosts) < 1024) {
				studioReferenceCooldowns.hosts[key] = deadline
			}
		}
		studioReferenceCooldowns.Unlock()
	}
	return response, nil
}
