package service

import (
	"context"
	"io"
	"net/http"
	"os"
	"os/exec"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// Explicit opt-in only. The browser and Docker lifecycle are real; the broker's
// HTTP boundary serves a closed fixture without contacting a public site.
func TestWebpageRenderLinuxWorker(t *testing.T) {
	if os.Getenv("WEBPAGE_RENDERER_TEST_LINUX") != "1" {
		t.Skip("requires dedicated Linux Docker host")
	}
	require.Equal(t, "linux", runtime.GOOS)
	configureSSRFTestFetchSetting(t)
	for _, scenario := range []string{"javascript", "cancel"} {
		t.Run(scenario, func(t *testing.T) {
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			name := "webpage-render-" + common.GetUUID()
			checked := false
			client := &http.Client{Transport: webpageRenderTransport(func(req *http.Request) (*http.Response, error) {
				require.Equal(t, "safe.example", req.URL.Host)
				require.Equal(t, http.MethodGet, req.Method)
				var body, kind string
				switch req.URL.Path {
				case "/":
					inspect, stop := context.WithTimeout(req.Context(), 5*time.Second)
					defer stop()
					out, err := exec.CommandContext(inspect, "docker", "inspect", "--format", `{{.HostConfig.NetworkMode}} {{.HostConfig.NanoCpus}} {{.HostConfig.Memory}} {{.HostConfig.PidsLimit}} {{.HostConfig.ReadonlyRootfs}} {{.HostConfig.Privileged}} {{.Config.User}}`, name).Output()
					require.NoError(t, err)
					require.Equal(t, "none 1000000000 536870912 128 true false 1000:1000", strings.TrimSpace(string(out)))
					checked = true
					if scenario == "cancel" {
						cancel()
						return nil, ctx.Err()
					}
					body, kind = `<title>fixture</title><body>initial<script src="/app.js"></script></body>`, "text/html"
				case "/app.js":
					body, kind = `fetch('/data').then(r=>r.text()).then(s=>document.body.textContent=s)`, "application/javascript"
				case "/data":
					body, kind = "rendered by JavaScript", "text/plain"
				default:
					t.Fatalf("unexpected broker request: %s", req.URL.Path)
				}
				return &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": {kind}}, Body: io.NopCloser(strings.NewReader(body))}, nil
			})}
			page, err := renderWebpageWorker(ctx, "https://safe.example/", name, client)
			require.True(t, checked, "worker never requested fixture: %v", err)
			if scenario == "cancel" {
				require.Error(t, err)
				assert.Nil(t, page)
			} else {
				require.NoError(t, err)
				require.NotNil(t, page)
				assert.Equal(t, "rendered by JavaScript", page.Markdown)
			}
			check, stop := context.WithTimeout(context.Background(), 5*time.Second)
			defer stop()
			out, err := exec.CommandContext(check, "docker", "ps", "-aq", "--filter", "name="+name).Output()
			require.NoError(t, err)
			assert.Empty(t, strings.TrimSpace(string(out)), "worker left behind")
		})
	}
}

// TestWebpageRenderLiveEgressLinux renders a real JavaScript-heavy public page
// end to end through the hardened worker: the broker fetches live resources on
// the app side and the Chromium inside the network=none container executes
// them. Opt-in because it contacts the public internet:
//
//	WEBPAGE_RENDERER_TEST_LINUX=1 WEBPAGE_RENDERER_LIVE=1 \
//	  go test -run TestWebpageRenderLiveEgressLinux -count=1 -v
func TestWebpageRenderLiveEgressLinux(t *testing.T) {
	if os.Getenv("WEBPAGE_RENDERER_TEST_LINUX") != "1" || os.Getenv("WEBPAGE_RENDERER_LIVE") != "1" {
		t.Skip("requires dedicated Linux Docker host and opt-in live egress")
	}
	require.Equal(t, "linux", runtime.GOOS)
	target := os.Getenv("WEBPAGE_RENDERER_LIVE_URL")
	if target == "" {
		target = "https://pixrouter.com/"
	}
	image := strings.TrimSpace(os.Getenv("WEBPAGE_RENDERER_IMAGE"))
	profile := strings.TrimSpace(os.Getenv("WEBPAGE_RENDERER_SECCOMP"))
	require.NotEmpty(t, image, "WEBPAGE_RENDERER_IMAGE must point at the built renderer image")
	require.NotEmpty(t, profile, "WEBPAGE_RENDERER_SECCOMP must point at the renderer seccomp profile")

	client := newWebpageRenderHTTPClient()
	defer client.CloseIdleConnections()
	ctx, cancel := context.WithTimeout(context.Background(), 40*time.Second)
	defer cancel()
	page, err := renderWebpageWorker(ctx, target, "webpage-render-live-"+common.GetUUID(), client)
	require.NoError(t, err)
	require.NotNil(t, page)
	t.Logf("live render title=%q markdown=%q bytes=%d", page.Title, page.Markdown, page.Bytes)
	require.NotEmpty(t, page.Markdown, "the rendered page must contain real JavaScript-executed content")
}
