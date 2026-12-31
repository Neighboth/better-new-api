package discordbot

import (
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/bwmarrin/discordgo"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type discordTransport func(*http.Request) (*http.Response, error)

func (f discordTransport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func instructionBot(t *testing.T, permissions int64, serve func(*http.Request) (int, string)) *Bot {
	t.Helper()
	previous := currentSettings()
	setCurrentSettings(Settings{Enabled: true, GuildID: "23", Prefix: "!", ImageChannelID: "12", VideoChannelID: "12", VideoEnabled: true, VideoModel: "video", ImageModel: "image"})
	t.Cleanup(func() { setCurrentSettings(previous) })
	b, err := NewBot()
	require.NoError(t, err)
	t.Cleanup(b.Stop)
	s := b.Session
	s.State.User = &discordgo.User{ID: "7", Bot: true}
	require.NoError(t, s.State.GuildAdd(&discordgo.Guild{ID: "23", Roles: []*discordgo.Role{{ID: "23", Permissions: permissions}}, Channels: []*discordgo.Channel{{ID: "12", GuildID: "23"}}, Members: []*discordgo.Member{{User: s.State.User, GuildID: "23"}}}))
	rest := s.Client.Transport.(discordREST)
	rest.pause = &retryPause{}
	rest.base = discordTransport(func(r *http.Request) (*http.Response, error) {
		code, body := serve(r)
		return &http.Response{Request: r, StatusCode: code, Header: http.Header{}, Body: io.NopCloser(strings.NewReader(body))}, nil
	})
	s.Client.Transport = rest
	return b
}

func TestDiscordInstructionRespectsRetryAfter(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var calls int
		b := instructionBot(t, discordgo.PermissionAdministrator, func(r *http.Request) (int, string) { calls++; return 429, `{"retry_after":0.5}` })
		rest := b.Session.Client.Transport.(discordREST)
		base := rest.base
		rest.base = discordTransport(func(r *http.Request) (*http.Response, error) {
			res, err := base.RoundTrip(r)
			res.Header.Set("Retry-After", "640")
			return res, err
		})
		b.Session.Client.Transport = rest
		b.ensurePinnedInstructionEmbeds(b.Session, currentSettings())
		time.Sleep(639 * time.Second)
		b.ensurePinnedInstructionEmbeds(b.Session, currentSettings())
		assert.Equal(t, 1, calls)
	})
}

const oldInstruction = `{"id":"10","channel_id":"12","author":{"id":"7","bot":true},"embeds":[{"title":"Image channel","description":"help\n\n` + "`discordbot-instructions-v1`" + `"}]}`

func TestDiscordInstructionMovesOnceAndSurvivesReconnect(t *testing.T) {
	var writes []string
	var sent string
	pins := `{"items":[{"message":` + oldInstruction + ` }],"has_more":false}`
	foreign := strings.NewReplacer(`"id":"10"`, `"id":"9"`, `"id":"7"`, `"id":"8"`).Replace(oldInstruction)
	latest := `[{"id":"11","channel_id":"12","author":{"id":"8"}},` + oldInstruction + `]`
	b := instructionBot(t, discordgo.PermissionAdministrator, func(r *http.Request) (int, string) {
		path := strings.TrimPrefix(r.URL.Path, "/api/v9/channels/12/")
		if r.Method != "GET" {
			writes = append(writes, r.Method+" "+path)
		}
		switch r.Method + " " + path {
		case "GET messages/pins":
			if r.URL.Query().Get("before") == "" {
				return 200, `{"items":[{"pinned_at":"2026-12-13T00:00:00+00:00","message":` + foreign + `}],"has_more":true}`
			}
			assert.Equal(t, "2026-12-13T00:00:00+00:00", r.URL.Query().Get("before"))
			return 200, pins
		case "GET messages":
			return 200, latest
		case "POST messages":
			var data struct {
				Embeds []*discordgo.MessageEmbed `json:"embeds"`
			}
			if !assert.NoError(t, common.DecodeJson(r.Body, &data)) || !assert.Len(t, data.Embeds, 1) {
				return 400, `{}`
			}
			assert.Contains(t, data.Embeds[0].Description, "!video")
			assert.Contains(t, data.Embeds[0].Description, "--duration")
			assert.NotContains(t, data.Embeds[0].Description, "discordbot-instructions-v1")
			embeds, _ := common.Marshal(data.Embeds)
			sent = fmt.Sprintf(`{"id":"12","channel_id":"12","author":{"id":"7","bot":true},"embeds":%s}`, embeds)
			return 200, sent
		case "PATCH messages/12":
			return 200, sent
		case "PUT messages/pins/12":
			latest = `[{"id":"13","type":6,"channel_id":"12"},` + sent + `]`
			pins = `{"items":[{"message":` + sent + `}],"has_more":false}`
			return 204, ""
		case "DELETE messages/10":
			return 204, ""
		}
		t.Errorf("unexpected route %s", r.URL.Path)
		return 400, `{}`
	})
	b.ensurePinnedInstructionEmbeds(b.Session, currentSettings())
	restarted, err := NewBot()
	require.NoError(t, err)
	t.Cleanup(restarted.Stop)
	restarted.Session.State = b.Session.State
	restarted.Session.Client = b.Session.Client
	restarted.ensurePinnedInstructionEmbeds(restarted.Session, currentSettings())
	assert.Equal(t, []string{"POST messages", "PUT messages/pins/12", "DELETE messages/10", "PATCH messages/12"}, writes)
}

func TestDiscordInstructionPinFailureAdoptsPendingSend(t *testing.T) {
	var writes []string
	var pending string
	b := instructionBot(t, discordgo.PermissionAdministrator, func(r *http.Request) (int, string) {
		path := strings.TrimPrefix(r.URL.Path, "/api/v9/channels/12/")
		if r.Method != "GET" {
			writes = append(writes, r.Method+" "+path)
		}
		switch r.Method + " " + path {
		case "GET messages/pins":
			return 200, `{"items":[{"message":` + oldInstruction + `}],"has_more":false}`
		case "GET messages":
			return 200, `[` + pending + `{"id":"11","channel_id":"12","author":{"id":"8"}}]`
		case "POST messages":
			data, err := io.ReadAll(r.Body)
			require.NoError(t, err)
			sent := `{"id":"14","channel_id":"12","author":{"id":"7","bot":true},` + string(data[1:])
			pending = sent + ","
			return 200, sent
		case "PATCH messages/14":
			return 200, pending[:len(pending)-1]
		case "PUT messages/pins/14":
			if len(writes) == 2 {
				return 403, `{}`
			}
			return 204, ""
		case "DELETE messages/10":
			return 204, ""
		}
		t.Errorf("unexpected route %s", r.URL.Path)
		return 400, `{}`
	})
	require.Error(t, reconcileInstruction(t.Context(), b.Session, "12", currentSettings()))
	require.Equal(t, []string{"POST messages", "PUT messages/pins/14"}, writes)
	require.NoError(t, reconcileInstruction(t.Context(), b.Session, "12", currentSettings()))
	assert.Equal(t, []string{"POST messages", "PUT messages/pins/14", "PATCH messages/14", "PUT messages/pins/14", "DELETE messages/10"}, writes)
}

func TestDiscordInstructionMissingReadPermissionCannotPost(t *testing.T) {
	var calls int
	b := instructionBot(t, discordgo.PermissionViewChannel|discordgo.PermissionSendMessages|discordgo.PermissionEmbedLinks|1<<51, func(r *http.Request) (int, string) { calls++; return 200, `[]` })
	b.ensurePinnedInstructionEmbeds(b.Session, currentSettings())
	assert.Zero(t, calls)
}

func TestDiscordInstructionGatewayCoalescesAndStops(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var calls int
		b := instructionBot(t, discordgo.PermissionAdministrator, func(r *http.Request) (int, string) { calls++; return 403, `{"message":"permission denied"}` })
		event := &discordgo.MessageCreate{Message: &discordgo.Message{ID: "40", Author: &discordgo.User{ID: "8"}, ChannelID: "12", GuildID: "23"}}
		b.messageCreate(b.Session, event)
		b.messageCreate(b.Session, event)
		time.Sleep(5 * time.Second)
		synctest.Wait()
		assert.Equal(t, 1, calls)
		b.messageCreate(b.Session, event)
		time.Sleep(time.Minute)
		synctest.Wait()
		assert.Equal(t, 1, calls)
		b.Stop()
		time.Sleep(10 * time.Minute)
		synctest.Wait()
		assert.Equal(t, 1, calls)
	})
}
