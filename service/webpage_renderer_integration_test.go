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
