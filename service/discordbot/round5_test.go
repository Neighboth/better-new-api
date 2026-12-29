package discordbot

import (
	"bytes"
	"context"
	"io"
	"net/http"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/service"
	"github.com/QuantumNous/new-api/setting/operation_setting"
	"github.com/bwmarrin/discordgo"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// captureDiscord wraps the session transport so a test can inspect every
// Discord API request (method, path and body) while still using instructionBot.
func captureDiscord(t *testing.T, b *Bot) *[]string {
	t.Helper()
	rest := b.Session.Client.Transport.(discordREST)
	base := rest.base
	var mu sync.Mutex
	var requests []string
	rest.base = discordTransport(func(r *http.Request) (*http.Response, error) {
		var raw []byte
		if r.Body != nil {
			raw, _ = io.ReadAll(r.Body)
			r.Body = io.NopCloser(bytes.NewReader(raw))
		}
		mu.Lock()
		requests = append(requests, r.Method+" "+r.URL.Path+" "+string(raw))
		mu.Unlock()
		res, err := base.RoundTrip(r)
		if err != nil {
			return res, err
		}
		if strings.HasPrefix(r.URL.Path, "/interactions/") && res.StatusCode == 200 {
			body := []byte(`{}`)
			_, _ = io.ReadAll(res.Body)
			_ = res.Body.Close()
			res.Body = io.NopCloser(bytes.NewReader(body))
		}
		return res, nil
	})
	b.Session.Client.Transport = rest
	return &requests
}

func joined(requests []string) string {
	return strings.Join(requests, "\n")
}

func componentInteraction(userID, channelID, guildID, customID string, values []string) *discordgo.InteractionCreate {
	return &discordgo.InteractionCreate{Interaction: &discordgo.Interaction{
		Type: discordgo.InteractionMessageComponent, ID: "42", AppID: "7", Token: "fixture",
		ChannelID: channelID, GuildID: guildID,
		Member: &discordgo.Member{User: &discordgo.User{ID: userID}},
		Data:   discordgo.MessageComponentInteractionData{CustomID: customID, Values: values},
	}}
}

func chatSettings() Settings {
	settings := currentSettings()
	settings.ChatChannelID = "12"
	settings.AutoReplyChannelID = ""
	settings.ImageChannelID = ""
	settings.VideoChannelID = ""
	setCurrentSettings(settings)
	return settings
}

func TestChatFooterShowsModelDisplayNameTurnAndOwnerButtons(t *testing.T) {
	b, m, replies := discordRelayFixture(t, func(w http.ResponseWriter, r *http.Request) {
		require.Equal(t, "/v1/chat/completions", r.URL.Path)
		_, _ = io.WriteString(w, `{"choices":[{"message":{"content":"hello there"}}]}`)
	})
	require.NoError(t, model.DB.AutoMigrate(&model.Model{}))
	require.NoError(t, model.DB.Create(&model.Model{ModelName: "footer-model", DisplayName: "Footer Label"}).Error)
	settings := chatSettings()
	settings.AutoReplyModel = "footer-model"
	setCurrentSettings(settings)
	b.handleAutoReply(b.Session, m, settings, "7")
	require.Len(t, *replies, 1)
	assert.Contains(t, (*replies)[0], "hello there")
	assert.Contains(t, (*replies)[0], "Footer Label")
	assert.Contains(t, (*replies)[0], "Turn 1")
	assert.Contains(t, (*replies)[0], "Reset Memory")
	assert.Contains(t, (*replies)[0], "Change Language")
	assert.Contains(t, (*replies)[0], "dmemreset:8")
	assert.Contains(t, (*replies)[0], "dlang:open:")

	m.Content = "second question"
	b.handleAutoReply(b.Session, m, settings, "7")
	require.Len(t, *replies, 2)
	assert.Contains(t, (*replies)[1], "Turn 2")
}

func TestResetMemoryButtonIsOwnerOnlyAndChannelScoped(t *testing.T) {
	b, _, replies := discordRelayFixture(t, func(w http.ResponseWriter, r *http.Request) {})
	settings := chatSettings()
	b.historyMu.Lock()
	b.UserHistory["8@12"] = []MessageHistory{{Role: "user", Content: "hi"}}
	b.UserHistory["8@99"] = []MessageHistory{{Role: "user", Content: "other channel"}}
	b.historyMu.Unlock()

	// Another user clicking the owner's reset button is rejected.
	b.HandleInteraction(b.Session, componentInteraction("9", "12", "23", "dmemreset:8", nil))
	require.Len(t, *replies, 1)
	assert.Contains(t, (*replies)[0], "Only the user who received this reply can reset their memory")
	b.historyMu.RLock()
	assert.Len(t, b.UserHistory["8@12"], 1)
	b.historyMu.RUnlock()

	// The owner resets only their own memory in this channel.
	b.HandleInteraction(b.Session, componentInteraction("8", "12", "23", "dmemreset:8", nil))
	require.Len(t, *replies, 2)
	assert.Contains(t, (*replies)[1], "reset for this channel")
	b.historyMu.RLock()
	assert.Empty(t, b.UserHistory["8@12"])
	assert.Len(t, b.UserHistory["8@99"], 1, "memory in another channel must stay intact")
	b.historyMu.RUnlock()
	_ = settings
}

func TestChangeLanguageShowsEightSiteLanguagesAndTranslatesEphemerally(t *testing.T) {
	b, _, replies := discordRelayFixture(t, func(w http.ResponseWriter, r *http.Request) {})
	key := registerEmbed("chat", map[string]string{
		"reply": "assistant answer", "bot": "Helper", "model": "gpt-4o-mini", "turn": "3", "owner": "8",
	})
	b.HandleInteraction(b.Session, componentInteraction("8", "12", "23", "dlang:open:"+key, nil))
	require.Len(t, *replies, 1)
	open := (*replies)[0]
	for _, label := range []string{"English", "Türkçe", "简体中文", "繁體中文", "Français", "Русский", "日本語", "Tiếng Việt"} {
		assert.Contains(t, open, label)
	}
	assert.Contains(t, open, `"flags":64`, "the language picker must be ephemeral")
	assert.Contains(t, open, "dlang:pick:"+key)

	b.HandleInteraction(b.Session, componentInteraction("8", "12", "23", "dlang:pick:"+key, []string{"tr"}))
	require.Len(t, *replies, 2)
	translated := (*replies)[1]
	assert.Contains(t, translated, "Hafızayı Sıfırla")
	assert.Contains(t, translated, "Tur 3")
	assert.Contains(t, translated, "Dili Değiştir")
	assert.Contains(t, translated, "assistant answer", "user/AI content is preserved")
	assert.Contains(t, translated, `"flags":32832`, "translated embed must stay ephemeral (V2+ephemeral)")
}

func TestMentioningBotInChatTriggersReplyWithoutMentionInHistory(t *testing.T) {
	var chatBodies []string
	b, m, replies := discordRelayFixture(t, func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		chatBodies = append(chatBodies, string(raw))
		_, _ = io.WriteString(w, `{"choices":[{"message":{"content":"pong"}}]}`)
	})
	settings := chatSettings()
	setCurrentSettings(settings)
	m.GuildID = "23"
	m.ChannelID = "12"
	m.Content = "<@7> merhaba bot"
	b.messageCreate(b.Session, m)
	require.Len(t, *replies, 1)
	assert.Contains(t, (*replies)[0], "pong")
	require.Len(t, chatBodies, 1)
	assert.Contains(t, chatBodies[0], "merhaba bot")
	assert.NotContains(t, chatBodies[0], "<@7>")
}

func TestDirectMediaMessageInVideoChannelTriggersGenerationAndKeepsPromptMessage(t *testing.T) {
	const videoBytes = "\x00\x00\x00\x18ftypisom"
	var submissions atomic.Int32
	b, _, _ := discordRelayFixture(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v1/videos":
			submissions.Add(1)
			w.WriteHeader(202)
			_, _ = io.WriteString(w, `{"id":"task_public","status":"queued"}`)
		case "/v1/videos/task_public":
			_, _ = io.WriteString(w, `{"id":"task_public","status":"completed"}`)
		case "/v1/videos/task_public/content":
			_, _ = io.WriteString(w, videoBytes)
		default:
			w.WriteHeader(400)
		}
	})
	requests := captureDiscord(t, b)
	require.NoError(t, model.DB.AutoMigrate(&model.StudioItem{}))
	message := &discordgo.MessageCreate{Message: &discordgo.Message{
		ID: "77", Author: &discordgo.User{ID: "8"}, Content: "a man", ChannelID: "12", GuildID: "23",
	}}
	b.messageCreate(b.Session, message)
	require.EqualValues(t, 1, submissions.Load())
	all := joined(*requests)
	assert.NotContains(t, all, "DELETE /api/v9/channels/12/messages/77", "the initiating message must be kept")
	assert.Contains(t, all, "POST /api/v9/channels/12/messages")
	// While a generation is active for the user, new messages are removed.
	waited, release, ok := generations.acquire(b.ctx, "user:2", "8", "12")
	require.True(t, ok)
	require.False(t, waited)
	requests2Start := len(*requests)
	chatter := &discordgo.MessageCreate{Message: &discordgo.Message{
		ID: "78", Author: &discordgo.User{ID: "8"}, Content: "another prompt", ChannelID: "12", GuildID: "23",
	}}
	b.messageCreate(b.Session, chatter)
	release()
	allNew := strings.Join((*requests)[requests2Start:], "\n")
	assert.Contains(t, allNew, "DELETE /api/v9/channels/12/messages/78")
	assert.EqualValues(t, 1, submissions.Load(), "a busy user's chatter must not start another generation")
}

func TestDirectMediaImageChannelAndNonGenerationChatterCleanup(t *testing.T) {
	const png = "iVBORw0KGgph"
	var imageCalls atomic.Int32
	b, _, _ := discordRelayFixture(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/v1/images/generations" {
			imageCalls.Add(1)
			_, _ = io.WriteString(w, `{"data":[{"b64_json":"`+png+`"}]}`)
			return
		}
		w.WriteHeader(400)
	})
	settings := currentSettings()
	settings.VideoChannelID = ""
	settings.ImageChannelID = "12"
	settings.ImageModel = "image"
	setCurrentSettings(settings)
	requests := captureDiscord(t, b)
	msg := &discordgo.MessageCreate{Message: &discordgo.Message{
		ID: "80", Author: &discordgo.User{ID: "8"}, Content: "a red apple", ChannelID: "12", GuildID: "23",
	}}
	b.messageCreate(b.Session, msg)
	require.EqualValues(t, 1, imageCalls.Load())
	assert.NotContains(t, joined(*requests), "DELETE /api/v9/channels/12/messages/80")

	// An unknown prefix command is not a generation request: it is removed.
	requestsBefore := len(*requests)
	chatter := &discordgo.MessageCreate{Message: &discordgo.Message{
		ID: "81", Author: &discordgo.User{ID: "8"}, Content: "!definitelynotacommand", ChannelID: "12", GuildID: "23",
	}}
	b.messageCreate(b.Session, chatter)
	assert.Contains(t, strings.Join((*requests)[requestsBefore:], "\n"), "DELETE /api/v9/channels/12/messages/81")
}

func TestMediaValidationRequiresValidQualityDurationAndPromptWhenModelConfigured(t *testing.T) {
	settings := currentSettings()
	settings.Enabled = true
	settings.VideoChannelID = "12"
	settings.VideoEnabled = true
	settings.VideoModel = "strict-video"
	playground := operation_setting.GetPlaygroundSetting()
	previous := append([]operation_setting.MediaModel(nil), playground.VideoModels...)
	t.Cleanup(func() { playground.VideoModels = previous })
	playground.VideoModels = []operation_setting.MediaModel{{
		Model: "strict-video", Qualities: []string{"high"}, Durations: []int{10},
		Ratios: []string{"16:9"}, MaxPromptLength: 30,
		ReferenceImage: true, MaxReferenceImages: 1, MaxTotalReferences: 4,
		ReferenceImageWeight: 1,
	}}
	base := mediaCommand{channel: "12", user: "8", prompt: "a calm sea", kind: "video", video: true}

	missing := base
	err := missing.validate(settings)
	require.Error(t, err)
	assert.Contains(t, localizedError("en", err), "choose a valid duration")
	missing.options.duration, missing.options.durationSet = 10, true
	err = missing.validate(settings)
	require.Error(t, err)
	assert.Contains(t, localizedError("en", err), "choose a valid quality")

	invalid := base
	invalid.options = mediaOptions{duration: 15, durationSet: true, quality: "low", ratio: "1:1"}
	err = invalid.validate(settings)
	require.Error(t, err)
	assert.Contains(t, localizedError("en", err), "Duration 15s is not supported")
	invalid.options.duration = 10
	err = invalid.validate(settings)
	require.Error(t, err)
	assert.Contains(t, localizedError("en", err), `Quality "low" is not supported`)

	valid := base
	valid.options = mediaOptions{duration: 10, durationSet: true, quality: "high", ratio: "16:9"}
	require.NoError(t, valid.validate(settings))
	assert.Equal(t, 10, valid.resolved.duration)
	assert.Equal(t, "high", valid.resolved.quality)

	long := valid
	long.prompt = strings.Repeat("x", 31)
	err = long.validate(settings)
	require.Error(t, err)
	assert.Contains(t, localizedError("tr", err), "30 karakter")

	invalid.options = mediaOptions{duration: 10, durationSet: true, quality: "high", ratio: "16:9"}
	require.NoError(t, invalid.validate(settings))
	payload := buildVideoPayload("strict-video", "a calm sea", "start", "end", []string{"ref"}, service.StudioReferenceCounts{Images: 1}, invalid.resolved)
	assert.Equal(t, 10, payload["duration"])
	assert.Equal(t, "high", payload["quality"])
	assert.Equal(t, "16:9", payload["ratio"])
	assert.Equal(t, "end", payload["end_frame"])
	assert.Equal(t, "start", payload["start_frame"])
}

func TestInvalidDirectVideoAttemptIsRejectedAndRemoved(t *testing.T) {
	var submissions atomic.Int32
	b, _, replies := discordRelayFixture(t, func(w http.ResponseWriter, r *http.Request) {
		submissions.Add(1)
		w.WriteHeader(400)
	})
	settings := currentSettings()
	settings.VideoChannelID = "12"
	settings.VideoEnabled = true
	settings.VideoModel = "strict-video"
	setCurrentSettings(settings)
	playground := operation_setting.GetPlaygroundSetting()
	previous := append([]operation_setting.MediaModel(nil), playground.VideoModels...)
	t.Cleanup(func() { playground.VideoModels = previous })
	playground.VideoModels = []operation_setting.MediaModel{{Model: "strict-video", Qualities: []string{"high"}, Durations: []int{5}, Ratios: []string{"16:9"}}}
	requests := captureDiscord(t, b)
	msg := &discordgo.MessageCreate{Message: &discordgo.Message{
		ID: "90", Author: &discordgo.User{ID: "8"}, Content: "a man --quality low", ChannelID: "12", GuildID: "23",
	}}
	b.messageCreate(b.Session, msg)
	assert.Zero(t, submissions.Load(), "invalid options must be rejected before calling the relay")
	assert.NotEmpty(t, *replies)
	all := joined(*requests)
	assert.Contains(t, all, "DELETE /api/v9/channels/12/messages/90")
}

func TestGenerationQueueSerializesPerAccount(t *testing.T) {
	generations = newGenerationQueue()
	waited, release, ok := generations.acquire(context.Background(), "user:2", "8", "12")
	require.True(t, ok)
	require.False(t, waited)
	assert.True(t, generations.userBusy("8"))
	assert.True(t, generations.channelBusy("12"))

	acquired := make(chan bool, 1)
	released := make(chan struct{})
	go func() {
		waited2, release2, ok2 := generations.acquire(context.Background(), "user:2", "8", "12")
		if !ok2 {
			acquired <- false
			return
		}
		acquired <- waited2
		close(released)
		release2()
	}()
	select {
	case <-acquired:
		t.Fatal("second generation must wait for the first one of the same account")
	case <-time.After(30 * time.Millisecond):
	}
	assert.False(t, generations.userBusy("99"))
	release()
	select {
	case waited2 := <-acquired:
		assert.True(t, waited2, "the waiting generation resumes after the first finishes")
	case <-time.After(time.Second):
		t.Fatal("waiting generation did not resume")
	}
	<-released
	assert.False(t, generations.userBusy("8"))
}

func TestOnlyLinkedAccountsToggleSemantics(t *testing.T) {
	t.Run("toggle on requires link and rejects unlinked user with link prompt", func(t *testing.T) {
		var calls atomic.Int32
		b, m, replies := discordRelayFixture(t, func(w http.ResponseWriter, r *http.Request) {
			calls.Add(1)
			_, _ = io.WriteString(w, `{"data":[]}`)
		})
		settings := currentSettings()
		settings.OnlyLinkedAccounts = true
		setCurrentSettings(settings)
		m.Author.ID = "99"
		b.handleCommand(b.Session, m, currentSettings())
		assert.Zero(t, calls.Load())
		assert.Contains(t, strings.Join(*replies, ""), "Link your site account")
	})

	t.Run("toggle off uses shared identity so linked user is not charged and unlinked users work", func(t *testing.T) {
		var authHeaders []string
		b, m, _ := discordRelayFixture(t, func(w http.ResponseWriter, r *http.Request) {
			authHeaders = append(authHeaders, r.Header.Get("Authorization"))
			_, _ = io.WriteString(w, `{"data":[]}`)
		})
		t.Setenv("DISCORD_RELAY_API_KEY", "sk-fixtureShared")
		settings := currentSettings()
		settings.OnlyLinkedAccounts = false
		setCurrentSettings(settings)
		m.Content = "!imagine blue"
		m.Author.ID = "8"
		b.handleCommand(b.Session, m, settings)
		m.Author.ID = "99"
		b.handleCommand(b.Session, m, settings)
		require.Len(t, authHeaders, 2)
		var shared model.Token
		require.NoError(t, model.DB.Where("key = ?", strings.TrimPrefix(authHeaders[0], "Bearer sk-")).First(&shared).Error)
		assert.Equal(t, "discord-bot", shared.Name, "the operator-provisioned shared key is reused")
		expected := "Bearer sk-" + shared.Key
		assert.Equal(t, expected, authHeaders[0])
		assert.Equal(t, expected, authHeaders[1])
		var linkedTokens int64
		require.NoError(t, model.DB.Model(&model.Token{}).Where("user_id = ? AND name LIKE ?", 2, "discord-bot:%").Count(&linkedTokens).Error)
		assert.Zero(t, linkedTokens, "linked account must not be charged when the switch is off")
	})

	t.Run("toggle off auto-provisions a hidden shared token when none exists", func(t *testing.T) {
		var authHeaders []string
		b, m, _ := discordRelayFixture(t, func(w http.ResponseWriter, r *http.Request) {
			authHeaders = append(authHeaders, r.Header.Get("Authorization"))
			_, _ = io.WriteString(w, `{"data":[]}`)
		})
		t.Setenv("DISCORD_RELAY_API_KEY", "")
		require.NoError(t, model.DB.Where("name = ?", "discord-bot").Delete(&model.Token{}).Error)
		settings := currentSettings()
		settings.OnlyLinkedAccounts = false
		setCurrentSettings(settings)
		m.Author.ID = "99"
		m.Content = "!imagine blue"
		b.handleCommand(b.Session, m, settings)
		require.Len(t, authHeaders, 1)
		var shared model.Token
		require.NoError(t, model.DB.Where("name = ?", "discord-bot:shared").First(&shared).Error)
		assert.Equal(t, 1, shared.UserId, "shared token belongs to the root administrator")
		assert.Equal(t, "Bearer sk-"+shared.Key, authHeaders[0])
	})
}

func TestRoleWhitelistControlsChatVideoAndDMMembership(t *testing.T) {
	b, _, replies := discordRelayFixture(t, func(w http.ResponseWriter, r *http.Request) {
		t.Error("role-restricted user must not reach the relay")
	})
	settings := chatSettings()
	settings.ChatRoleIDs = []string{"999"}
	settings.VideoRoleIDs = []string{"999"}
	settings.DMRoleIDs = []string{"999"}
	settings.GuildID = "23"
	setCurrentSettings(settings)
	guild, err := b.Session.State.Guild("23")
	require.NoError(t, err)
	guild.Members = append(guild.Members, &discordgo.Member{User: &discordgo.User{ID: "55"}, GuildID: "23", Roles: []string{"111"}})

	msg := &discordgo.MessageCreate{Message: &discordgo.Message{
		ID: "95", Author: &discordgo.User{ID: "55"}, Content: "hello", ChannelID: "12", GuildID: "23",
	}}
	b.messageCreate(b.Session, msg)
	require.NotEmpty(t, *replies)
	assert.Contains(t, (*replies)[0], "required role")
	assert.False(t, b.roleAllowedFor(b.Session, "", "55", "dm", settings), "a member without the DM role is rejected in DMs")

	guild.Members = append(guild.Members, &discordgo.Member{User: &discordgo.User{ID: "56"}, GuildID: "23", Roles: []string{"999"}})
	assert.True(t, b.roleAllowedFor(b.Session, "", "56", "dm", settings))
	assert.True(t, b.roleAllowedFor(b.Session, "23", "56", "chat", settings))
}

func TestVideoComponentButtonsRespondForOwnerAndRejectOthers(t *testing.T) {
	b, _, replies := discordRelayFixture(t, func(w http.ResponseWriter, r *http.Request) {})
	b.HandleInteraction(b.Session, componentInteraction("9", "12", "23", "dv:dm:8:discord-task_missing", nil))
	require.NotEmpty(t, *replies)
	assert.Contains(t, (*replies)[0], "Only the user who created this")
	b.HandleInteraction(b.Session, componentInteraction("8", "12", "23", "dv:dm:8:discord-task_missing", nil))
	all := joined(*replies)
	assert.Contains(t, all, `"type":5`, "the owner receives an immediate deferred ephemeral ack")
	assert.Contains(t, all, "no longer available")
	b.HandleInteraction(b.Session, componentInteraction("8", "12", "23", "dv:del:8:discord-task_missing", nil))
	all = joined(*replies)
	assert.Contains(t, all, `"type":6`, "delete acknowledges the interaction instead of ignoring it")
}

func TestInstructionsEmbedNeverShowsLegacyMarker(t *testing.T) {
	settings := Settings{Prefix: "!", Language: "tr", VideoEnabled: true, VideoModel: "video", VideoChannelID: "12", ImageChannelID: "12", EmbedColor: 0x00ff00}
	embed := instructionEmbed(settings, "12")
	require.NotNil(t, embed)
	assert.NotContains(t, embed.Description, legacyInstructionMarker)
	assert.True(t, strings.HasSuffix(embed.Description, instructionMessageMarker))
	assert.Contains(t, strings.ToLower(embed.Title), "video")
	msg := &discordgo.Message{ID: "123", ChannelID: "12", Author: &discordgo.User{ID: "7"}, Embeds: []*discordgo.MessageEmbed{embed}}
	assert.True(t, isInstruction(msg, "7", "12"))
	legacy := &discordgo.Message{ID: "124", ChannelID: "12", Author: &discordgo.User{ID: "7"}, Embeds: []*discordgo.MessageEmbed{{Title: "Image channel", Description: "help\n\n`discordbot-instructions-v1`"}}}
	assert.True(t, isInstruction(legacy, "7", "12"), "legacy pinned guides must still be recognised for cleanup")
}

func TestBotErrorsHideInternalDetails(t *testing.T) {
	b, m, replies := discordRelayFixture(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(403)
		_, _ = io.WriteString(w, `{"error":{"message":"internal-provider-secret"}}`)
	})
	settings := chatSettings()
	setCurrentSettings(settings)
	m.GuildID = "23"
	m.ChannelID = "12"
	m.Content = "hello"
	b.messageCreate(b.Session, m)
	require.Len(t, *replies, 1)
	reply := (*replies)[0]
	assert.NotContains(t, reply, "internal-provider-secret")
	assert.Contains(t, reply, "can't help with your request right now")
}

func TestParseMediaFlags(t *testing.T) {
	prompt, opts := parseMediaFlags([]string{"a", "man", "--quality", "high", "--duration=10", "--ratio", "16:9", "--end"})
	assert.Equal(t, "a man", prompt)
	assert.Equal(t, "high", opts.quality)
	assert.Equal(t, 10, opts.duration)
	assert.True(t, opts.durationSet)
	assert.Equal(t, "16:9", opts.ratio)
	assert.True(t, opts.endFlag)

	_, invalid := parseMediaFlags([]string{"x", "--duration", "abc"})
	assert.True(t, invalid.durationInvalid)
}

func TestAttachmentClassificationRespectsModelLimits(t *testing.T) {
	playground := operation_setting.GetPlaygroundSetting()
	previous := append([]operation_setting.MediaModel(nil), playground.VideoModels...)
	t.Cleanup(func() { playground.VideoModels = previous })
	playground.VideoModels = []operation_setting.MediaModel{{
		Model: "ref-video", ReferenceImage: true, MaxReferenceImages: 1, VideoReference: true,
		MaxVideoReferences: 1, AudioReference: true, MaxAudioReferences: 1,
		ReferenceFileLimits: operation_setting.ReferenceFileLimits{ImageMaxMiB: 2, VideoMaxMiB: 4, AllowedFormats: []string{"png", "mp4"}},
	}}
	modelCfg := service.FindMediaModel("video", "ref-video")
	require.NotNil(t, modelCfg)
	attachments := []*discordgo.MessageAttachment{
		{URL: "https://cdn.discordapp.com/attachments/1/a.png", Filename: "a.png", ContentType: "image/png", Size: 1 << 20},
		{URL: "https://cdn.discordapp.com/attachments/1/b.png", Filename: "b.png", ContentType: "image/png", Size: 1 << 20},
		{URL: "https://cdn.discordapp.com/attachments/1/c.mp4", Filename: "c.mp4", ContentType: "video/mp4", Size: 2 << 20},
		{URL: "https://cdn.discordapp.com/attachments/1/d.mp3", Filename: "d.mp3", ContentType: "audio/mpeg", Size: 1 << 20},
		{URL: "https://cdn.discordapp.com/attachments/1/e.png", Filename: "e.png", ContentType: "image/png", Size: 3 << 20},
	}
	startRef, endRef, refs, invalid := classifyAttachments(attachments, modelCfg, true, false)
	require.NotNil(t, startRef)
	assert.Equal(t, "a.png", startRef.Name)
	assert.Nil(t, endRef)
	assert.True(t, invalid, "disallowed audio format and oversized image must be flagged")
	require.Len(t, refs, 2)
	assert.Equal(t, "image", refs[0].Kind)
	assert.Equal(t, "video", refs[1].Kind)
}
