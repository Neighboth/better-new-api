package discordbot

import (
	"bytes"
	"context"
	"io"
	"log"
	"net/http"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/bwmarrin/discordgo"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestBusyMessageHandlerWarnsThenDeletesOnlySecondMessageAndWarning(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		generations = newGenerationQueue()
		b := instructionBot(t, 0, func(r *http.Request) (int, string) { return 200, `{"id":"21","channel_id":"12"}` })
		requests := captureDiscord(t, b)
		_, release, ok := generations.acquire(b.ctx, "user:2", "8", "12")
		require.True(t, ok)
		defer release()
		b.messageCreate(b.Session, &discordgo.MessageCreate{Message: &discordgo.Message{ID: "second", ChannelID: "12", GuildID: "23", Author: &discordgo.User{ID: "8"}, Content: "another"}})
		synctest.Wait()
		assert.Contains(t, joined(*requests), "already being processed")
		assert.NotContains(t, joined(*requests), "DELETE ", "warning must remain readable for a few seconds")
		time.Sleep(5 * time.Second)
		synctest.Wait()
		all := joined(*requests)
		assert.Contains(t, all, "DELETE /api/v9/channels/12/messages/second")
		assert.Contains(t, all, "DELETE /api/v9/channels/12/messages/21")
		assert.NotContains(t, all, "/messages/first")
		assert.True(t, generations.userBusy("8"), "cleanup must not release the original generation")
	})
}

func TestBusyCleanupPermissionFailureIsLoggedWithoutCancellingGeneration(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		generations = newGenerationQueue()
		b := instructionBot(t, 0, func(r *http.Request) (int, string) { return 200, `{"id":"21","channel_id":"12"}` })
		m := &discordgo.MessageCreate{Message: &discordgo.Message{ID: "second", ChannelID: "12", GuildID: "23", Author: &discordgo.User{ID: "8"}, Content: "!video another"}}
		rest := b.Session.Client.Transport.(discordREST)
		base := rest.base
		rest.base = discordTransport(func(r *http.Request) (*http.Response, error) {
			if r.Method == http.MethodDelete {
				return &http.Response{StatusCode: 403, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(`{"message":"Missing Permissions"}`))}, nil
			}
			return base.RoundTrip(r)
		})
		b.Session.Client.Transport = rest
		var logs bytes.Buffer
		previous := log.Writer()
		log.SetOutput(&logs)
		defer log.SetOutput(previous)
		_, release, ok := generations.acquire(b.ctx, "user:2", "8", "12")
		require.True(t, ok)
		defer release()
		b.messageCreate(b.Session, m)
		time.Sleep(5 * time.Second)
		synctest.Wait()
		assert.Contains(t, logs.String(), "Discord busy cleanup failed")
		assert.True(t, generations.userBusy("8"))
	})
}

func TestGenerationQueueAtomicallyReservesUsersBeforeBillingAccountWait(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		q := newGenerationQueue()
		_, release, ok := q.acquire(context.Background(), "shared", "other", "12")
		require.True(t, ok)
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()
		first := make(chan bool, 1)
		go func() {
			_, free, accepted := q.acquire(ctx, "shared", "8", "12")
			if accepted {
				free()
			}
			first <- accepted
		}()
		synctest.Wait()
		assert.True(t, q.userBusy("8"), "a queued request already owns its Discord user")
		second := make(chan bool, 1)
		go func() {
			_, free, accepted := q.acquire(ctx, "shared", "8", "12")
			if accepted {
				free()
			}
			second <- accepted
		}()
		synctest.Wait()
		select {
		case accepted := <-second:
			assert.False(t, accepted, "a duplicate must be rejected, not queued")
		default:
			t.Error("duplicate was left waiting behind the billing lock")
		}
		release()
		synctest.Wait()
		assert.True(t, <-first)
	})
}
