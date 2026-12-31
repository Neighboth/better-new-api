package discordbot

import (
	"fmt"
	"io"
	"net/http"
	"regexp"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/setting/operation_setting"
	"github.com/bwmarrin/discordgo"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func wizardCatalog(t *testing.T) {
	t.Helper()
	p := operation_setting.GetPlaygroundSetting()
	previous := append([]operation_setting.MediaModel(nil), p.VideoModels...)
	t.Cleanup(func() { p.VideoModels = previous })
	p.VideoModels = []operation_setting.MediaModel{{Model: "video", DisplayName: "Video One", Durations: []int{5, 10}, Qualities: []string{"high", "low"}, Ratios: []string{"16:9"}, Constraints: []operation_setting.MediaModelConstraint{{Durations: []int{10}, QualitiesOnly: []string{"low"}}}}}
}

func wizardClick(t *testing.T, b *Bot, replies *[]string, action, user string, values ...string) {
	t.Helper()
	pattern := regexp.MustCompile(`"custom_id":"(dmw:[^" ]+:` + action + `)"`)
	var id string
	for n := len(*replies) - 1; n >= 0; n-- {
		if match := pattern.FindStringSubmatch((*replies)[n]); len(match) > 1 {
			id = match[1]
			break
		}
	}
	require.NotEmpty(t, id, "missing wizard action %s", action)
	i := componentInteraction(user, "12", "23", id, values)
	i.Message = &discordgo.Message{ID: "21", ChannelID: "12"}
	b.HandleInteraction(b.Session, i)
}

func TestMediaWizardMessageWaitsForOwnerSelectionsAndConfirmation(t *testing.T) {
	var calls atomic.Int32
	b, m, replies := discordRelayFixture(t, func(w http.ResponseWriter, r *http.Request) { calls.Add(1); w.WriteHeader(400) })
	wizardCatalog(t)
	m.Content = "a calm sea"
	b.messageCreate(b.Session, m)
	assert.Zero(t, calls.Load(), "a prompt with missing model/options must not reach the provider")
	require.Contains(t, strings.Join(*replies, "\n"), "Media settings")
	wizardClick(t, b, replies, "pick", "9", "video")
	assert.Contains(t, (*replies)[len(*replies)-1], "Only the user")
	assert.Zero(t, calls.Load())
	wizardClick(t, b, replies, "pick", "8", "video")
	wizardClick(t, b, replies, "next", "8")
	wizardClick(t, b, replies, "pick", "8", "5")
	wizardClick(t, b, replies, "next", "8")
	wizardClick(t, b, replies, "pick", "8", "high")
	wizardClick(t, b, replies, "next", "8")
	wizardClick(t, b, replies, "pick", "8", "16:9")
	wizardClick(t, b, replies, "next", "8")
	assert.Zero(t, calls.Load())
	wizardClick(t, b, replies, "confirm", "8")
	assert.EqualValues(t, 1, calls.Load())
	wizardClick(t, b, replies, "confirm", "8")
	assert.EqualValues(t, 1, calls.Load(), "a replay must not submit twice")
}

func TestMediaWizardExplicitCompleteCommandBypassesSetup(t *testing.T) {
	var calls atomic.Int32
	b, m, _ := discordRelayFixture(t, func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		_, _ = io.WriteString(w, `{"error":{"message":"fixture"}}`)
	})
	wizardCatalog(t)
	m.Content = "!video a calm sea --model video --duration 5 --quality high --ratio 16:9"
	b.messageCreate(b.Session, m)
	assert.EqualValues(t, 1, calls.Load())
}

func wizardAction(t *testing.T, replies []string, action string) string {
	t.Helper()
	pattern := regexp.MustCompile(`"custom_id":"(dmw:[^" ]+:` + action + `)"`)
	for n := len(replies) - 1; n >= 0; n-- {
		if match := pattern.FindStringSubmatch(replies[n]); len(match) > 1 {
			return match[1]
		}
	}
	t.Fatalf("missing wizard action %s", action)
	return ""
}

func wizardReview(t *testing.T, b *Bot, replies *[]string) {
	t.Helper()
	for _, value := range []string{"video", "5", "high", "16:9"} {
		wizardClick(t, b, replies, "pick", "8", value)
		wizardClick(t, b, replies, "next", "8")
	}
}

func TestMediaWizardConcurrentConfirmationStartsExactlyOneJob(t *testing.T) {
	var calls atomic.Int32
	b, m, replies := discordRelayFixture(t, func(w http.ResponseWriter, r *http.Request) { calls.Add(1); w.WriteHeader(400) })
	wizardCatalog(t)
	m.Content = "sea"
	b.messageCreate(b.Session, m)
	wizardReview(t, b, replies)
	id := wizardAction(t, *replies, "confirm")
	start := make(chan struct{})
	var workers sync.WaitGroup
	for range 2 {
		workers.Go(func() {
			<-start
			i := componentInteraction("8", "12", "23", id, nil)
			i.Message = &discordgo.Message{ID: "21"}
			b.HandleInteraction(b.Session, i)
		})
	}
	close(start)
	workers.Wait()
	assert.EqualValues(t, 1, calls.Load())
}

func TestMediaWizardConfirmRechecksCurrentRolePermission(t *testing.T) {
	var calls atomic.Int32
	b, m, replies := discordRelayFixture(t, func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		w.WriteHeader(http.StatusBadRequest)
	})
	wizardCatalog(t)
	m.Content = "sea"
	b.messageCreate(b.Session, m)
	wizardReview(t, b, replies)

	settings := currentSettings()
	settings.VideoRoleIDs = []string{"999"}
	setCurrentSettings(settings)
	wizardClick(t, b, replies, "confirm", "8")

	assert.Zero(t, calls.Load(), "permission loss at confirmation must not start generation")
	assert.Contains(t, strings.Join(*replies, "\n"), "required role")
	var mediaCount int64
	require.NoError(t, model.DB.Model(&model.DiscordMedia{}).Count(&mediaCount).Error)
	assert.Zero(t, mediaCount, "provenance is created only after the final permission gate")
}

func TestMediaWizardRejectsStaleRevisionAndRemovedModelBeforeSubmission(t *testing.T) {
	var calls atomic.Int32
	b, m, replies := discordRelayFixture(t, func(w http.ResponseWriter, r *http.Request) { calls.Add(1); w.WriteHeader(400) })
	wizardCatalog(t)
	m.Content = "sea"
	b.messageCreate(b.Session, m)
	stale := wizardAction(t, *replies, "pick")
	wizardReview(t, b, replies)
	i := componentInteraction("8", "12", "23", stale, []string{"video"})
	i.Message = &discordgo.Message{ID: "21"}
	b.HandleInteraction(b.Session, i)
	assert.Contains(t, (*replies)[len(*replies)-1], "outdated")
	operation_setting.GetPlaygroundSetting().VideoModels = []operation_setting.MediaModel{{Model: "replacement"}}
	wizardClick(t, b, replies, "confirm", "8")
	assert.Zero(t, calls.Load(), "an old confirmation cannot submit a removed model")
}

func TestMediaWizardRecomputesConditionalOptionsAndClearsChangedModel(t *testing.T) {
	b, m, replies := discordRelayFixture(t, func(w http.ResponseWriter, r *http.Request) { t.Error("setup must not submit") })
	wizardCatalog(t)
	p := operation_setting.GetPlaygroundSetting()
	p.VideoModels = append(p.VideoModels, operation_setting.MediaModel{Model: "other", Durations: []int{3}})
	m.Content = "sea"
	b.messageCreate(b.Session, m)
	wizardReview(t, b, replies)
	for range 3 {
		wizardClick(t, b, replies, "back", "8")
	}
	wizardClick(t, b, replies, "pick", "8", "10")
	wizardClick(t, b, replies, "next", "8")
	last := (*replies)[len(*replies)-1]
	assert.Contains(t, last, `"value":"low"`)
	assert.NotContains(t, last, `"value":"high"`)
	assert.Contains(t, last, `"disabled":true`, "invalidated quality must be selected again")
	for range 2 {
		wizardClick(t, b, replies, "back", "8")
	}
	wizardClick(t, b, replies, "pick", "8", "other")
	wizardClick(t, b, replies, "next", "8")
	last = (*replies)[len(*replies)-1]
	assert.Contains(t, last, `"value":"3"`)
	assert.NotContains(t, last, `"default":true`, "duration from another model must not survive")
}

func TestMediaWizardPaginationCancellationAndTimeoutThroughHandlers(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		oldQueue := generations
		generations = newGenerationQueue()
		defer func() { generations = oldQueue }()
		var replies []string
		b := instructionBot(t, 0, func(r *http.Request) (int, string) {
			raw, _ := io.ReadAll(r.Body)
			replies = append(replies, string(raw))
			return 200, `{"id":"21","channel_id":"12"}`
		})
		wizardCatalog(t)
		p := operation_setting.GetPlaygroundSetting()
		p.VideoModels = nil
		for n := range 26 {
			p.VideoModels = append(p.VideoModels, operation_setting.MediaModel{Model: fmt.Sprintf("v%d", n), DisplayName: fmt.Sprintf("Video %d", n)})
		}
		m := &discordgo.MessageCreate{Message: &discordgo.Message{ID: "20", ChannelID: "12", GuildID: "23", Author: &discordgo.User{ID: "8"}, Content: "sea"}}
		b.messageCreate(b.Session, m)
		assert.NotContains(t, replies[len(replies)-1], `"value":"v25"`)
		wizardClick(t, b, &replies, "nextpage", "8")
		assert.Contains(t, replies[len(replies)-1], `"value":"v25"`)
		wizardClick(t, b, &replies, "cancel", "8")
		assert.Contains(t, replies[len(replies)-1], "cancelled")
		b.messageCreate(b.Session, m)
		id := wizardAction(t, replies, "pick")
		synctest.Wait()
		time.Sleep(10 * time.Minute)
		synctest.Wait()
		assert.Contains(t, replies[len(replies)-1], "expired")
		i := componentInteraction("8", "12", "23", id, []string{"v0"})
		i.Message = &discordgo.Message{ID: "21"}
		b.HandleInteraction(b.Session, i)
		assert.Contains(t, replies[len(replies)-1], "expired")
	})
}

func TestMediaSlashCommandsExposeModelAndSize(t *testing.T) {
	var commands []discordgo.ApplicationCommand
	b := instructionBot(t, 0, func(r *http.Request) (int, string) {
		require.NoError(t, common.DecodeJson(r.Body, &commands))
		return 200, `[]`
	})
	b.registerSlashCommands(b.Session)
	for _, c := range commands {
		if c.Name != "imagine" && c.Name != "video" {
			continue
		}
		var names []string
		for _, o := range c.Options {
			names = append(names, o.Name)
		}
		assert.Contains(t, names, "model")
		assert.Contains(t, names, "size")
	}
}
