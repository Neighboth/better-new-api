package service

import (
	"bufio"
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"time"

	"github.com/QuantumNous/new-api/common"
)

var ErrWebpageRendererUnavailable = errors.New("isolated webpage renderer unavailable")
var ErrWebpageRendererBusy = errors.New("webpage renderer is busy")
var ErrWebpageRenderTimeout = fmt.Errorf("page rendering timed out: %w", context.DeadlineExceeded)
var ErrWebpageEmptyDOM = errors.New("the rendered page contains no readable DOM content")
var ErrWebpageAccessChallenge = errors.New("the page returned an access challenge; browser verification or authentication is required")

type WebpageHTTPError struct {
	Status int
}

func (e *WebpageHTTPError) Error() string {
	return fmt.Sprintf("the page answered HTTP %d", e.Status)
}

const (
	webpageRenderTimeout = 25 * time.Second
	webpageResourceLimit = 2 << 20
	webpageNetworkLimit  = 8 << 20
	webpageRequestLimit  = 64
)

var webpageRenderSlots = make(chan struct{}, 2)

type RenderedWebpage struct {
	Title    string `json:"title"`
	Markdown string `json:"markdown"`
	Bytes    int    `json:"bytes"`
}

// The container has no network interface. Every browser resource is fulfilled
// over this bounded stdio protocol by a credential-free, DNS-pinning HTTP broker.
type webpageRenderMessage struct {
	Type     string            `json:"type"`
	ID       int               `json:"id,omitempty"`
	URL      string            `json:"url,omitempty"`
	Status   int               `json:"status,omitempty"`
	Headers  map[string]string `json:"headers,omitempty"`
	Body     string            `json:"body,omitempty"`
	Error    string            `json:"error,omitempty"`
	Title    string            `json:"title,omitempty"`
	Markdown string            `json:"markdown,omitempty"`
}

func WebpageRendererConfigured() bool {
	return strings.TrimSpace(os.Getenv("WEBPAGE_RENDERER_IMAGE")) != "" || strings.TrimSpace(os.Getenv("WEBPAGE_RENDERER_SOCKET")) != ""
}

// Rendering never inherits permissive private-network settings or proxy/TLS
// bypasses intended for trusted provider channels. Admin filters may narrow it.
func webpageRenderProtection() (*common.SSRFProtection, bool, error) {
	p, enabled, err := currentFetchProtection()
	if err != nil {
		return nil, true, err
	}
	policy := common.SSRFProtection{AllowedPorts: []int{80, 443}, ApplyIPFilterForDomain: true}
	if enabled && p != nil {
		policy = *p
		policy.AllowedPorts = nil
		for _, port := range []int{80, 443} {
			if len(p.AllowedPorts) == 0 {
				policy.AllowedPorts = append(policy.AllowedPorts, port)
				continue
			}
			for _, allowed := range p.AllowedPorts {
				if allowed == port {
					policy.AllowedPorts = append(policy.AllowedPorts, port)
					break
				}
			}
		}
		if len(policy.AllowedPorts) == 0 {
			policy.AllowedPorts = []int{-1}
		}
	}
	policy.AllowPrivateIp = false
	policy.ApplyIPFilterForDomain = true
	return &policy, true, nil
}

func validateWebpageRenderURL(target string) error {
	if len(target) > 8192 {
		return fmt.Errorf("page URL is too long")
	}
	u, err := url.Parse(target)
	if err != nil || u.Hostname() == "" || (u.Scheme != "http" && u.Scheme != "https") || u.User != nil || strings.Contains(u.Host, "%") {
		return fmt.Errorf("only public HTTP(S) URLs without credentials are allowed")
	}
	port := 80
	if u.Scheme == "https" {
		port = 443
	}
	if u.Port() != "" {
		port, err = strconv.Atoi(u.Port())
		if err != nil {
			return fmt.Errorf("invalid page port")
		}
	}
	policy, _, err := webpageRenderProtection()
	if err != nil {
		return err
	}
	return policy.ValidateNetworkTarget(u.Hostname(), port)
}

func ValidatePublicWebpageURL(target string) error {
	return validateWebpageRenderURL(target)
}

func newWebpageRenderHTTPClient() *http.Client {
	dialer := &protectedFetchDialer{resolver: net.DefaultResolver, dialContext: (&net.Dialer{Timeout: 5 * time.Second}).DialContext, getProtection: webpageRenderProtection}
	return &http.Client{
		Transport: &http.Transport{DialContext: dialer.DialContext, TLSHandshakeTimeout: 5 * time.Second, ResponseHeaderTimeout: 5 * time.Second, MaxResponseHeaderBytes: 32 << 10, MaxIdleConns: 8, MaxIdleConnsPerHost: 2, IdleConnTimeout: 30 * time.Second},
		Timeout:   8 * time.Second,
		// Chromium follows redirects, so each hop returns through the broker.
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
}

// NewPublicWebpageHTTPClient never inherits provider-only private-network,
// proxy or TLS bypass settings. Each dial resolves, checks and pins public IPs.
// Callers must keep its redirect policy or narrow it further.
func NewPublicWebpageHTTPClient() *http.Client {
	return newWebpageRenderHTTPClient()
}

type webpageResourceBroker struct {
	client   *http.Client
	limits   *webRequestLimits
	blocked  error
	requests int
	bytes    int
}

func (b *webpageResourceBroker) fetch(ctx context.Context, message webpageRenderMessage) webpageRenderMessage {
	response := webpageRenderMessage{Type: "response", ID: message.ID}
	b.requests++
	if b.requests > webpageRequestLimit || b.bytes >= webpageNetworkLimit {
		response.Error = "page network budget exceeded"
		return response
	}
	if err := validateWebpageRenderURL(message.URL); err != nil {
		response.Error = "page resource URL is not allowed"
		return response
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, message.URL, nil)
	if err != nil {
		response.Error = "invalid page resource"
		return response
	}
	req.Header.Set("Accept", "text/html,application/xhtml+xml,text/css,application/javascript,application/json,text/plain;q=0.9")
	req.Header.Set("User-Agent", "NewAPIWebpageRenderer/1.0")
	limits := b.limits
	if limits == nil {
		limits = webpageLimits
	}
	res, err := limits.get(b.client, req)
	if err != nil {
		var limited *WebRateLimitError
		if errors.As(err, &limited) || errors.Is(err, ErrWebRequestCapacity) {
			b.blocked = err
		}
		response.Error = "page resource fetch failed"
		return response
	}
	defer res.Body.Close()
	limit := min(webpageResourceLimit, webpageNetworkLimit-b.bytes)
	body, err := io.ReadAll(io.LimitReader(res.Body, int64(limit)+1))
	b.bytes += len(body)
	if err != nil || len(body) > limit {
		response.Error = "page resource size limit exceeded"
		return response
	}
	response.Status = res.StatusCode
	response.Headers = make(map[string]string)
	// Do not forward Set-Cookie, authentication challenges or arbitrary headers.
	for _, key := range []string{"Content-Type", "Location", "Content-Security-Policy", "Access-Control-Allow-Origin", "X-Content-Type-Options"} {
		if value := res.Header.Get(key); value != "" {
			response.Headers[key] = value
		}
	}
	response.Body = base64.StdEncoding.EncodeToString(body)
	return response
}

// serve keeps untrusted worker output bounded and rejects malformed protocol
// messages. In particular the worker cannot ask for POSTs, headers or credentials.
func (b *webpageResourceBroker) serve(ctx context.Context, input io.Reader, output io.Writer) (page *RenderedWebpage, resultErr error) {
	// Cancellation must interrupt both an idle worker and a worker that stops
	// reading responses. Checking ctx only between protocol messages is too late.
	stop := context.AfterFunc(ctx, func() {
		if closer, ok := input.(io.Closer); ok {
			_ = closer.Close()
		}
		if closer, ok := output.(io.Closer); ok {
			_ = closer.Close()
		}
	})
	defer func() {
		stop()
		if err := ctx.Err(); err != nil {
			page, resultErr = nil, err
		}
	}()
	scanner := bufio.NewScanner(input)
	scanner.Buffer(make([]byte, 4096), 256<<10)
	for scanner.Scan() {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		var message webpageRenderMessage
		if err := common.Unmarshal(scanner.Bytes(), &message); err != nil {
			return nil, fmt.Errorf("invalid renderer response")
		}
		switch message.Type {
		case "request":
			if message.ID <= 0 || b.requests >= webpageRequestLimit {
				return nil, fmt.Errorf("page request limit exceeded")
			}
			response := b.fetch(ctx, message)
			if b.blocked != nil {
				return nil, b.blocked
			}
			encoded, err := common.Marshal(response)
			if err != nil {
				return nil, err
			}
			if _, err = output.Write(append(encoded, '\n')); err != nil {
				return nil, err
			}
		case "done":
			if len(message.Markdown) > 96000 || len(message.Title) > 4096 {
				return nil, fmt.Errorf("renderer text size limit exceeded")
			}
			if strings.TrimSpace(message.Markdown) == "" {
				return nil, ErrWebpageEmptyDOM
			}
			return &RenderedWebpage{Title: message.Title, Markdown: message.Markdown, Bytes: b.bytes}, nil
		case "error":
			// Never reflect arbitrary worker diagnostics (URLs, payloads or paths).
			switch message.Error {
			case "navigation_timeout":
				return nil, ErrWebpageRenderTimeout
			case "upstream_http":
				if message.Status >= 400 && message.Status <= 599 {
					return nil, &WebpageHTTPError{Status: message.Status}
				}
			case "access_challenge":
				return nil, ErrWebpageAccessChallenge
			case "empty_dom":
				return nil, ErrWebpageEmptyDOM
			}
			return nil, errors.New("page could not be rendered within isolation limits")
		default:
			return nil, fmt.Errorf("page could not be rendered within isolation limits")
		}
	}
	if err := scanner.Err(); err != nil {
		return nil, fmt.Errorf("renderer output limit exceeded: %w", err)
	}
	return nil, fmt.Errorf("renderer ended without a result")
}

func RenderWebpage(ctx context.Context, target string) (*RenderedWebpage, error) {
	client := newWebpageRenderHTTPClient()
	defer client.CloseIdleConnections()
	return renderWebpageWorker(ctx, target, "webpage-render-"+common.GetUUID(), client)
}

func renderWebpageWorker(ctx context.Context, target, name string, client *http.Client) (*RenderedWebpage, error) {
	if socket := strings.TrimSpace(os.Getenv("WEBPAGE_RENDERER_SOCKET")); socket != "" {
		if err := validateWebpageRenderURL(target); err != nil {
			return nil, err
		}
		select {
		case webpageRenderSlots <- struct{}{}:
		default:
			return nil, ErrWebpageRendererBusy
		}
		defer func() { <-webpageRenderSlots }()
		ctx, cancel := context.WithTimeout(ctx, webpageRenderTimeout)
		defer cancel()
		conn, err := (&net.Dialer{}).DialContext(ctx, "unix", socket)
		if err != nil {
			return nil, ErrWebpageRendererUnavailable
		}
		defer conn.Close()
		_ = conn.SetDeadline(time.Now().Add(webpageRenderTimeout))
		done := make(chan struct{})
		defer close(done)
		go func() {
			select {
			case <-ctx.Done():
				_ = conn.Close()
			case <-done:
			}
		}()
		initial, _ := common.Marshal(webpageRenderMessage{Type: "start", URL: target})
		if _, err := conn.Write(append(initial, '\n')); err != nil {
			return nil, ErrWebpageRendererUnavailable
		}
		broker := webpageResourceBroker{client: client}
		return broker.serve(ctx, conn, conn)
	}
	image := strings.TrimSpace(os.Getenv("WEBPAGE_RENDERER_IMAGE"))
	if image == "" {
		return nil, ErrWebpageRendererUnavailable
	}
	profile := strings.TrimSpace(os.Getenv("WEBPAGE_RENDERER_SECCOMP"))
	if profile == "" {
		return nil, ErrWebpageRendererUnavailable
	}
	if info, err := os.Stat(profile); err != nil || !info.Mode().IsRegular() {
		return nil, ErrWebpageRendererUnavailable
	}
	if err := validateWebpageRenderURL(target); err != nil {
		return nil, err
	}
	docker, err := exec.LookPath("docker")
	if err != nil {
		return nil, ErrWebpageRendererUnavailable
	}
	select {
	case webpageRenderSlots <- struct{}{}:
	default:
		return nil, ErrWebpageRendererBusy
	}
	defer func() { <-webpageRenderSlots }()
	ctx, cancel := context.WithTimeout(ctx, webpageRenderTimeout)
	defer cancel()
	args := []string{"run", "--rm", "--pull=never", "--name", name, "-i", "--network=none", "--read-only", "--memory=512m", "--memory-swap=512m", "--cpus=1", "--pids-limit=128", "--cap-drop=ALL", "--security-opt=no-new-privileges", "--security-opt=seccomp=" + profile, "--user=1000:1000", "--tmpfs=/tmp:rw,nosuid,nodev,size=64m", "--shm-size=64m", "--env=HOME=/tmp", "--entrypoint=node", image, "/app/render.mjs"}
	cmd := exec.CommandContext(ctx, docker, args...)
	stdin, err := cmd.StdinPipe()
	if err != nil {
		return nil, err
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		_ = stdin.Close()
		return nil, err
	}
	if err := cmd.Start(); err != nil {
		_ = stdin.Close()
		_ = stdout.Close()
		return nil, ErrWebpageRendererUnavailable
	}
	// Killing the docker CLI alone does not stop a running daemon-owned container.
	defer func() {
		cleanup, stop := context.WithTimeout(context.Background(), 5*time.Second)
		defer stop()
		_ = exec.CommandContext(cleanup, docker, "rm", "--force", name).Run()
	}()
	defer func() { _ = stdin.Close(); cancel(); _ = cmd.Wait() }()
	initial, _ := common.Marshal(webpageRenderMessage{Type: "start", URL: target})
	if _, err := stdin.Write(append(initial, '\n')); err != nil {
		return nil, fmt.Errorf("could not start isolated renderer")
	}
	broker := webpageResourceBroker{client: client}
	return broker.serve(ctx, stdout, stdin)
}
