package discordbot

import (
	"context"
	"io"
	"net/http"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestDiscordModelAccessSharesBotCooldown(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		prev := http.DefaultTransport
		defer func() { http.DefaultTransport = prev; discordPause = retryPause{} }()
		calls := 0
		http.DefaultTransport = discordTransport(func(r *http.Request) (*http.Response, error) {
			calls++
			return &http.Response{Request: r, StatusCode: 429, Header: http.Header{"Retry-After": {"300"}}, Body: io.NopCloser(strings.NewReader(`{"retry_after":600.1}`))}, nil
		})
		cfg := ModelGate{Active: true, GuildID: "123456789012345678", BotToken: "fixture"}
		for _, id := range []string{"101", "102"} {
			member, err := cfg.checkMember(context.Background(), id)
			require.Error(t, err)
			assert.False(t, member)
			time.Sleep(300 * time.Second)
		}
		assert.Equal(t, 1, calls)
		assert.Equal(t, time.Second, time.Until(discordPause.deadline()))
	})
}
