//go:build linux

package service

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/QuantumNous/new-api/model"
	"github.com/glebarez/sqlite"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

// TestPsiphonLiveTunnelLinux boots the real pinned psiphon-tunnel-core
// binary (provisioned from the official repository), waits for the tunnel
// to report Connected with live tunnels, and verifies a real public egress
// IP through the local SOCKS5 port. Opt-in because it downloads the runtime
// and contacts the Psiphon network:
//
//	PSIPHON_LIVE=1 go test -run TestPsiphonLiveTunnelLinux -count=1 -v -timeout 300s
func TestPsiphonLiveTunnelLinux(t *testing.T) {
	if os.Getenv("PSIPHON_LIVE") != "1" {
		t.Skip("set PSIPHON_LIVE=1 with working outbound access to verify a live Psiphon tunnel")
	}
	t.Chdir(t.TempDir()) // runtime/data directories must never leak into the repo

	previousDB := model.DB
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	require.NoError(t, err)
	require.NoError(t, db.AutoMigrate(&model.ProxyPoolChannelPsiphon{}, &model.Channel{}))
	model.DB = db
	const channelID = 999991
	t.Cleanup(func() {
		StopPsiphonForChannel(channelID)
		model.DB = previousDB
	})

	require.NoError(t, model.SetChannelPsiphon(channelID, true, "", "stopped", "", ""))

	started := time.Now()
	_, err = StartPsiphonForChannel(channelID)
	require.NoError(t, err, "provisioning and starting psiphon-tunnel-core must succeed")
	t.Logf("psiphon-tunnel-core started after %.1fs; waiting for Connected", time.Since(started).Seconds())

	deadline := time.Now().Add(150 * time.Second)
	status := GetPsiphonStatus(channelID)
	for time.Now().Before(deadline) && (status.Status != "connected" || status.EgressIP == "") {
		time.Sleep(3 * time.Second)
		status = GetPsiphonStatus(channelID)
	}
	t.Logf("status=%q egress=%q tunnels=%d err=%q after %.1fs",
		status.Status, status.EgressIP, status.TunnelCount, status.LastError, time.Since(started).Seconds())
	require.Equal(t, "connected", status.Status, "the Psiphon tunnel must report Connected")
	require.NotEmpty(t, status.EgressIP, "the runtime must observe a public egress IP")
	require.GreaterOrEqual(t, status.TunnelCount, 1, "at least one live tunnel must be established")

	direct := directPublicIP(t)
	assert.NotEqual(t, direct, status.EgressIP,
		"the tunnel egress must differ from the direct egress (direct=%s)", direct)

	proxyURL, ok := GetPsiphonProxyURL(channelID)
	require.True(t, ok)
	require.NotEmpty(t, proxyURL)
	client, err := GetHttpClientWithProxy(proxyURL)
	require.NoError(t, err)
	viaTunnel := publicIPOverClient(t, client)
	assert.NotEqual(t, direct, viaTunnel, "requests through the SOCKS5 port must exit via the tunnel")
	t.Logf("direct=%s tunnel-status=%s via-socks=%s", direct, status.EgressIP, viaTunnel)
}

func directPublicIP(t *testing.T) string {
	t.Helper()
	client, err := GetHttpClientWithProxy("")
	require.NoError(t, err)
	return publicIPOverClient(t, client)
}

func publicIPOverClient(t *testing.T, client *http.Client) string {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "https://api.ipify.org?format=json", nil)
	require.NoError(t, err)
	resp, err := client.Do(req)
	require.NoError(t, err)
	defer func() { _ = resp.Body.Close() }()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 4096))
	require.NoError(t, err)
	require.Equal(t, http.StatusOK, resp.StatusCode)
	var payload struct {
		IP string `json:"ip"`
	}
	require.NoError(t, json.Unmarshal(body, &payload))
	require.True(t, strings.Contains(payload.IP, "."), "expected an IPv4 public egress: %q", payload.IP)
	return payload.IP
}
