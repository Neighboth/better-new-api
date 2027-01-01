package discordbot

import (
	"context"
	"errors"
	"fmt"
	"log"
	"net/http"
	"reflect"
	"strings"
	"sync"
	"time"

	"github.com/QuantumNous/new-api/service"
	"github.com/bwmarrin/discordgo"
)

var (
	GlobalBot   *Bot
	globalBotMu sync.Mutex

	restartMu    sync.Mutex
	restartTimer *time.Timer
)

type Bot struct {
	Session      *discordgo.Session
	fetchImage   func(context.Context, string) (*http.Response, error)
	stop         context.CancelFunc
	ctx          context.Context
	instructions instructionQueue
	reconnectMu  sync.Mutex
	reconnecting bool

	historyMu    sync.RWMutex
	UserHistory  map[string][]MessageHistory // "userID@channelID" -> messages
	chatBranches map[string]chatBranch       // only successfully delivered bot message IDs
	historyEpoch map[string]uint64
	wizardMu     sync.Mutex
	mediaWizards map[string]*mediaWizard

	ownerMu       sync.Mutex
	ownerSessions map[string]*ownerSession     // discord user id -> authenticated session
	ownerAuth     map[string]*ownerAuthRequest // discord user id -> pending password challenge
}

type MessageHistory struct {
	Role      string
	Content   string
	Timestamp time.Time
	AuthorID  string
}

func StartBot() error {
	globalBotMu.Lock()
	defer globalBotMu.Unlock()

	settings := SyncSettingsFromOptions()
	if !settings.Enabled {
		stopBotLocked()
		log.Printf("Discord bot disabled or prerequisites missing; not starting")
		return nil
	}
	if strings.TrimSpace(settings.BotToken) == "" {
		stopBotLocked()
		log.Printf("Discord bot is enabled but discord_bot.token is empty; not starting")
		return nil
	}
	stopBotLocked()

	bot, err := NewBot()
	if err != nil {
		log.Printf("Failed to initialize Discord bot: %v", err)
		return err
	}
	if err := bot.Start(); err != nil {
		bot.Stop()
		log.Printf("Failed to start Discord bot: %v", err)
		return err
	}

	GlobalBot = bot
	log.Printf("Discord bot started successfully")
	return nil
}

func StopBot() {
	globalBotMu.Lock()
	defer globalBotMu.Unlock()
	stopBotLocked()
}

func stopBotLocked() {
	if GlobalBot == nil {
		return
	}
	GlobalBot.Stop()
	GlobalBot = nil
	log.Printf("Discord bot stopped")
}

// ReconcileSettings also runs after the periodic database refresh. Disable
// synchronously; only an actual enabled configuration change queues a restart.
func ReconcileSettings() {
	restartMu.Lock()
	defer restartMu.Unlock()
	previous := currentSettings()
	next := SyncSettingsFromOptions()
	if !next.Enabled {
		if restartTimer != nil {
			restartTimer.Stop()
			restartTimer = nil
		}
		StopBot()
		return
	}
	if !reflect.DeepEqual(previous, next) || GlobalBot == nil {
		scheduleRestartLocked()
	}
}

func RestartBot() {
	restartMu.Lock()
	defer restartMu.Unlock()
	scheduleRestartLocked()
}

func scheduleRestartLocked() {
	if restartTimer != nil {
		restartTimer.Stop()
	}
	restartTimer = time.AfterFunc(2*time.Second, func() {
		if err := StartBot(); err != nil {
			log.Printf("Discord bot restart failed: %v", err)
		}
	})
}

func NewBot() (*Bot, error) {
	session, err := discordgo.New("Bot " + currentSettings().BotToken)
	if err != nil {
		return nil, err
	}

	session.ShouldRetryOnRateLimit = false
	session.MaxRestRetries = 0
	session.Client.Transport = discordREST{base: http.DefaultTransport, pause: &discordPause}
	session.Client.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	ctx, cancel := context.WithCancel(context.Background())
	bot := &Bot{
		ctx: ctx, stop: cancel,
		Session:       session,
		fetchImage:    service.FetchStudioReference,
		UserHistory:   make(map[string][]MessageHistory),
		ownerSessions: make(map[string]*ownerSession),
		ownerAuth:     make(map[string]*ownerAuthRequest),
	}

	session.AddHandler(bot.messageCreate)
	session.AddHandler(bot.ready)
	session.AddHandler(bot.HandleInteraction)

	// IntentMessageContent is a privileged intent: without it Discord delivers an
	// empty content field for every message, which made the bot ignore all
	// commands while still appearing online. It must also be enabled in the
	// Discord Developer Portal (Bot -> Privileged Gateway Intents).
	session.Identify.Intents = discordgo.IntentsGuilds |
		discordgo.IntentsGuildMessages |
		discordgo.IntentDirectMessages |
		discordgo.IntentMessageContent

	return bot, nil
}

func (b *Bot) Start() error {
	if err := b.Session.Open(); err != nil {
		return err
	}
	go b.connectionWatchdog()
	return nil
}

// connectionWatchdog keeps the gateway alive: "the bot sometimes goes
// offline" happened when the websocket silently died while the process kept
// running. Two consecutive missed heartbeats trigger a clean reconnect.
func (b *Bot) connectionWatchdog() {
	ticker := time.NewTicker(45 * time.Second)
	defer ticker.Stop()
	missed := 0
	for {
		select {
		case <-b.ctx.Done():
			return
		case <-ticker.C:
		}
		if b.ctx.Err() != nil || !currentSettings().Enabled || b.Session == nil {
			return
		}
		if b.Session.DataReady {
			missed = 0
			continue
		}
		missed++
		if missed < 2 {
			continue
		}
		missed = 0
		b.reconnectSession()
	}
}

func (b *Bot) reconnectSession() {
	b.reconnectMu.Lock()
	if b.reconnecting {
		b.reconnectMu.Unlock()
		return
	}
	b.reconnecting = true
	b.reconnectMu.Unlock()
	defer func() {
		b.reconnectMu.Lock()
		b.reconnecting = false
		b.reconnectMu.Unlock()
	}()
	if b.ctx.Err() != nil || !currentSettings().Enabled {
		return
	}
	log.Printf("Discord bot gateway heartbeat missed; reconnecting")
	_ = b.Session.Close()
	if err := b.Session.Open(); err != nil {
		log.Printf("Discord bot reconnect failed: %v", err)
	}
}

func (b *Bot) Stop() {
	if b.stop != nil {
		b.stop()
	}
	b.instructions.close()
	if b.Session != nil {
		_ = b.Session.Close()
	}
}

func (b *Bot) ready(s *discordgo.Session, event *discordgo.Ready) {
	defer func() {
		if recovered := recover(); recovered != nil {
			log.Printf("Discord ready handler panicked: %v", recovered)
		}
	}()
	if !currentSettings().Enabled {
		return
	}
	log.Printf("Discord bot logged in (id %s)", sessionUserID(s))

	b.registerSlashCommands(s)

	settings := currentSettings()
	statusText := settings.Status
	if settings.RPCEnabled && settings.RPCDetails != "" {
		statusText = strings.TrimSpace(settings.RPCDetails + " - " + settings.RPCState)
	}
	if statusText == "" {
		statusText = "Ready to help"
	}
	if err := s.UpdateGameStatus(0, statusText); err != nil {
		log.Printf("Discord bot could not update its status: %v", err)
	}
	go b.ensurePinnedInstructionEmbeds(s, settings)
}

func (b *Bot) registerSlashCommands(s *discordgo.Session) {
	commands := []*discordgo.ApplicationCommand{
		{Name: "link", Description: "Hesabını bağlamak için sana özel, beş dakikalık bağlantı ve kod al"},
		{
			Name:        "help",
			Description: "Bot komutlarını ve yeteneklerini gösterir",
		},
		{
			Name:        "reset",
			Description: "Bu kanaldaki sohbet hafızasını sıfırlar",
		},
		{
			Name:        "models",
			Description: "Kullanılabilir AI modellerini listeler",
		},
		{
			Name:        "imagine",
			Description: "Yapay zeka ile görsel üretir",
			Options: []*discordgo.ApplicationCommandOption{
				{
					Type:        discordgo.ApplicationCommandOptionString,
					Name:        "prompt",
					Description: "Görsel açıklaması",
					Required:    true,
				},
				{Type: discordgo.ApplicationCommandOptionAttachment, Name: "reference", Description: "İsteğe bağlı referans görüntüsü"},
				{Type: discordgo.ApplicationCommandOptionString, Name: "model", Description: "Site kataloğundaki görüntü modeli"},
				{Type: discordgo.ApplicationCommandOptionString, Name: "size", Description: "Modelin desteklediği boyut"},
				{Type: discordgo.ApplicationCommandOptionString, Name: "quality", Description: "Kalite (örn. standard, hd)"},
				{Type: discordgo.ApplicationCommandOptionString, Name: "ratio", Description: "En-boy oranı (örn. 1:1, 16:9)"},
			},
		},
		{
			Name:        "video",
			Description: "Yapay zeka ile video üretir; başlangıç/bitiş karesi ve referans ekler",
			Options: []*discordgo.ApplicationCommandOption{
				{
					Type:        discordgo.ApplicationCommandOptionString,
					Name:        "prompt",
					Description: "Video açıklaması",
					Required:    true,
				},
				{
					Type:        discordgo.ApplicationCommandOptionAttachment,
					Name:        "start_frame",
					Description: "İsteğe bağlı başlangıç karesi",
					Required:    false,
				},
				{
					Type:        discordgo.ApplicationCommandOptionAttachment,
					Name:        "end_frame",
					Description: "İsteğe bağlı bitiş karesi",
					Required:    false,
				},
				{Type: discordgo.ApplicationCommandOptionAttachment, Name: "reference", Description: "İsteğe bağlı referans görüntüsü"},
				{Type: discordgo.ApplicationCommandOptionAttachment, Name: "reference_video", Description: "İsteğe bağlı referans videosu"},
				{Type: discordgo.ApplicationCommandOptionAttachment, Name: "reference_audio", Description: "İsteğe bağlı referans sesi"},
				{Type: discordgo.ApplicationCommandOptionString, Name: "model", Description: "Site kataloğundaki video modeli"},
				{Type: discordgo.ApplicationCommandOptionString, Name: "size", Description: "Modelin desteklediği boyut"},
				{Type: discordgo.ApplicationCommandOptionString, Name: "quality", Description: "Kalite (örn. standard, high)"},
				{Type: discordgo.ApplicationCommandOptionInteger, Name: "duration", Description: "Süre (saniye)"},
				{Type: discordgo.ApplicationCommandOptionString, Name: "ratio", Description: "En-boy oranı (örn. 16:9, 9:16)"},
			},
		},
		{
			Name:        "stats",
			Description: "Sunucu ve sistem istatistiklerini gösterir",
		},
		{
			Name:        "ping",
			Description: "Bot gecikmesini ölçer",
		},
		{
			Name:        "owner",
			Description: "Yönetici kontrol panelini açar (DM)",
		},
	}
	if _, err := s.ApplicationCommandBulkOverwrite(sessionUserID(s), "", commands); err != nil {
		log.Printf("Discord slash command registration failed: %v", err)
	} else {
		log.Printf("Discord slash commands registered successfully (%d commands)", len(commands))
	}
}

func sessionUserID(s *discordgo.Session) string {
	s.State.RLock()
	defer s.State.RUnlock()
	if s.State.User == nil {
		return ""
	}
	return s.State.User.ID
}

func mentionsBot(content, botID string) bool {
	if botID == "" {
		return false
	}
	return strings.Contains(content, "<@"+botID+">") || strings.Contains(content, "<@!"+botID+">")
}

func stripBotMention(content, botID string) string {
	if botID == "" {
		return strings.TrimSpace(content)
	}
	content = strings.ReplaceAll(content, "<@!"+botID+">", " ")
	content = strings.ReplaceAll(content, "<@"+botID+">", " ")
	return strings.TrimSpace(content)
}

var mediaChannelCommands = map[string]bool{
	"help": true, "yardim": true, "yardım": true, "reset": true,
	"models": true, "modeller": true, "imagine": true, "resim": true,
	"video": true, "video-start": true, "video-start-frame": true, "video-baslat": true,
	"owner": true, "panel": true, "admin": true, "yonetim": true, "yönetim": true,
}

func (b *Bot) handleDirectMedia(s *discordgo.Session, m *discordgo.MessageCreate, settings Settings, kind string) {
	lang := NormalizeBotLanguage(settings.Language)
	prompt, opts := parseMediaFlags(strings.Fields(strings.TrimSpace(m.Content)))
	modelName := settings.ImageModel
	if kind == "video" {
		modelName = settings.VideoModel
	}
	if opts.model != "" {
		modelName = opts.model
	}
	model := service.FindMediaModel(kind, modelName)
	startRef, endRef, refs, invalid := classifyAttachments(m.Attachments, model, kind == "video" && opts.startFlag, kind == "video" && opts.endFlag)
	input := mediaCommand{
		username: m.Author.Username,
		channel:  m.ChannelID, guild: m.GuildID, user: m.Author.ID, prompt: prompt,
		kind: kind, video: kind == "video", options: opts,
		startRef: startRef, endRef: endRef, refs: refs, invalid: invalid,
		reference: m.Reference(), messageID: m.ID, lang: lang,
	}
	b.generateMedia(s, input, settings)
}

func (b *Bot) messageCreate(s *discordgo.Session, m *discordgo.MessageCreate) {
	defer func() {
		if recovered := recover(); recovered != nil {
			log.Printf("Discord message handler panicked: %v", recovered)
		}
	}()
	if m == nil || m.Message == nil {
		return
	}
	settings := currentSettings()
	if !settings.Enabled || (m.GuildID != "" && (strings.TrimSpace(settings.GuildID) == "" || m.GuildID != strings.TrimSpace(settings.GuildID))) {
		return
	}
	// Discord posts a channel notice every time someone pins a message. The
	// bot deletes those notices so the channel stays clean.
	if m.Type == discordgo.MessageTypeChannelPinnedMessage {
		if currentSettings().Enabled && m.ChannelID != "" && m.ID != "" {
			_ = s.ChannelMessageDelete(m.ChannelID, m.ID)
		}
		return
	}
	if m.Author == nil {
		return
	}

	botID := sessionUserID(s)
	if botID == "" {
		return
	}
	if m.GuildID != "" && (m.ChannelID == settings.ImageChannelID || m.ChannelID == settings.VideoChannelID) && !isInstruction(m.Message, botID, m.ChannelID) {
		b.refreshInstructions(s, m.ChannelID, true)
	}
	if m.Author.Bot || m.Author.ID == botID {
		return
	}
	content := strings.TrimSpace(m.Content)
	if content == "" && len(m.Attachments) == 0 {
		return
	}
	lang := NormalizeBotLanguage(settings.Language)

	// A pending owner-panel challenge consumes the next DM before anything else,
	// so the typed password is never treated as a command or auto-reply prompt.
	if m.GuildID == "" && b.consumeOwnerAuthReply(s, m) {
		return
	}

	// Direct messages respect the DM switch and DM role whitelist.
	if m.GuildID == "" {
		if !settings.DMEnabled {
			return
		}
		if !b.roleAllowedFor(s, "", m.Author.ID, "dm", settings) {
			_, _ = sendPanelReply(s, m.ChannelID, m.Reference(), textDisplay(botText(lang, "dm.denied")))
			return
		}
	}

	if mediaKindForChannel(settings, m.ChannelID) != "" && generations.userBusy(m.Author.ID) {
		b.rejectBusyMedia(s, mediaCommand{channel: m.ChannelID, user: m.Author.ID, messageID: m.ID, reference: m.Reference()}, settings)
		return
	}
	if settings.Prefix != "" && strings.HasPrefix(content, settings.Prefix) {
		if kind := mediaKindForChannel(settings, m.ChannelID); kind != "" {
			args := strings.Fields(strings.TrimPrefix(content, settings.Prefix))
			if len(args) == 0 || !mediaChannelCommands[strings.ToLower(args[0])] {
				_ = s.ChannelMessageDelete(m.ChannelID, m.ID)
				return
			}
		}
		b.handleCommand(s, m, settings)
		return
	}

	if mentionsBot(content, botID) && stripBotMention(content, botID) == "" && len(m.Attachments) == 0 {
		b.historyMu.RLock()
		epoch := b.historyEpoch[m.Author.ID+"@"+m.ChannelID]
		b.historyMu.RUnlock()
		if sent, err := sendPanelReply(s, m.ChannelID, m.Reference(), textDisplay(botText(lang, "chat.greeting"))); err == nil && sent != nil && sent.ID != "" {
			b.rememberChatReply(sent.ID, m.Message, nil, epoch)
		}
		return
	}
	// Video and image channels: any direct message is a generation prompt.
	if kind := mediaKindForChannel(settings, m.ChannelID); kind != "" {
		b.handleDirectMedia(s, m, settings, kind)
		return
	}

	chatChannelID := settings.ChatChannelID
	if chatChannelID == "" {
		chatChannelID = settings.AutoReplyChannelID
	}
	mentioned := mentionsBot(content, botID)
	_, replying := b.replyBranch(m.Message, botID)
	if (chatChannelID != "" && m.ChannelID == chatChannelID) || mentioned || replying || m.GuildID == "" {
		if m.GuildID != "" && !b.roleAllowedFor(s, m.GuildID, m.Author.ID, "chat", settings) {
			_, _ = sendPanelReply(s, m.ChannelID, m.Reference(), textDisplay(botText(lang, "role.denied")))
			return
		}
		b.handleAutoReply(s, m, settings, botID)
	}
}

func (b *Bot) handleAutoReply(s *discordgo.Session, m *discordgo.MessageCreate, settings Settings, botID string) {
	lang := NormalizeBotLanguage(settings.Language)
	content := stripBotMention(m.Content, botID)
	if content == "" {
		return
	}
	relay, err := b.relayFor(m.Author.ID, settings)
	if err != nil {
		if errors.Is(err, errLinkRequired) {
			key := registerMessageEmbed("link.required", nil, nil)
			_, _ = sendPanelReply(s, m.ChannelID, m.Reference(), renderEmbed(key, embedDescriptor{Kind: "msg", Data: map[string]string{"msg": "link.required"}}, lang)...)
			return
		}
		log.Printf("Discord auto-reply relay unavailable: %v", err)
		key := registerMessageEmbed("error.friendly", nil, nil)
		_, _ = sendPanelReply(s, m.ChannelID, m.Reference(), renderEmbed(key, embedDescriptor{Kind: "msg", Data: map[string]string{"msg": "error.friendly"}}, lang)...)
		return
	}
	// Explicit replies select their branch. Implicit history is scoped to
	// this author in the configured AI chat channel only.
	var history []MessageHistory
	if branch, ok := b.replyBranch(m.Message, botID); ok && !mentionsBot(m.Content, botID) {
		history = append(history, branch.History...)
	}
	b.historyMu.RLock()
	userKey := m.Author.ID + "@" + m.ChannelID
	epoch := b.historyEpoch[userKey]
	chatChannel := settings.ChatChannelID
	if chatChannel == "" {
		chatChannel = settings.AutoReplyChannelID
	}
	if chatChannel != "" && m.ChannelID == chatChannel && m.GuildID != "" && m.MessageReference == nil && !mentionsBot(m.Content, botID) && len(history) == 0 {
		history = append(history, b.UserHistory[userKey]...)
	}
	b.historyMu.RUnlock()
	history = append(history, MessageHistory{Role: "user", Content: content, Timestamp: time.Now(), AuthorID: m.Author.ID})
	turns := historyTurns(history)

	systemPrompt := settings.AISystemPrompt
	if systemPrompt == "" {
		systemPrompt = "You are a helpful, friendly AI assistant. Reply concisely and format your text beautifully."
	}
	messages := []chatMessage{{Role: "system", Content: systemPrompt}}
	for _, entry := range history {
		messages = append(messages, chatMessage{Role: entry.Role, Content: entry.Content})
	}

	modelName := settings.AutoReplyModel
	if modelName == "" {
		modelName = "gpt-4o-mini"
	}

	reply, err := relay.callLocalChatCompletionWithTools(s, m, modelName, messages)
	ref := &discordgo.MessageReference{
		MessageID: m.ID,
		ChannelID: m.ChannelID,
		GuildID:   m.GuildID,
	}
	if err != nil {
		log.Printf("Discord auto-reply failed: %v", err)
		key := registerMessageEmbed("error.friendly", nil, nil)
		_, _ = sendPanelReply(s, m.ChannelID, ref, renderEmbed(key, embedDescriptor{Kind: "msg", Data: map[string]string{"msg": "error.friendly"}}, lang)...)
		return
	}

	history = append(history, MessageHistory{
		Role:      "assistant",
		Content:   reply,
		Timestamp: time.Now(),
		AuthorID:  sessionUserID(s),
	})

	data := map[string]string{
		"reply": reply,
		"bot":   settings.BotName,
		"model": modelName,
		"turn":  fmt.Sprintf("%d", turns),
		"owner": m.Author.ID,
	}
	key := registerEmbed("chat", data)
	if sent, err := sendPanelReply(s, m.ChannelID, ref, renderEmbed(key, embedDescriptor{Kind: "chat", Data: data}, lang)...); err != nil {
		log.Printf("Discord auto-reply could not be delivered: %v", err)
	} else if sent != nil && sent.ID != "" {
		b.rememberChatReply(sent.ID, m.Message, history, epoch)
	}
}

type chatMessage struct {
	Role       string     `json:"role"`
	Content    string     `json:"content"`
	ToolCalls  []ToolCall `json:"tool_calls,omitempty"`
	ToolCallID string     `json:"tool_call_id,omitempty"`
}

type chatMessageRequest struct {
	Model    string           `json:"model"`
	Messages any              `json:"messages"`
	Stream   bool             `json:"stream"`
	Tools    []ToolDefinition `json:"tools,omitempty"`
}

// callLocalChatCompletionWithTools handles conversational AI with native tool execution and permission checks.
func (relay *localRelay) callLocalChatCompletionWithTools(s *discordgo.Session, m *discordgo.MessageCreate, modelName string, initialMessages []chatMessage) (string, error) {
	_ = s.ChannelTyping(m.ChannelID)
	tools := GetDiscordBotTools()
	messages := make([]chatMessage, len(initialMessages))
	copy(messages, initialMessages)

	// The models regularly answer "I cannot browse the web" even when the
	// tool is offered. A short note in the system prompt keeps the assistant
	// aware of the tools it has.
	if note := toolsAwarenessPrompt(); note != "" {
		if len(messages) > 0 && messages[0].Role == "system" {
			messages[0].Content = messages[0].Content + "\n\n" + note
		} else {
			messages = append([]chatMessage{{Role: "system", Content: note}}, messages...)
		}
	}

	for turn := 0; turn < 4; turn++ {
		_ = s.ChannelTyping(m.ChannelID)
		request := chatMessageRequest{
			Model:    modelName,
			Messages: messages,
			Stream:   false,
			Tools:    tools,
		}
		var completion struct {
			Choices []struct {
				Message struct {
					Content   string     `json:"content"`
					ToolCalls []ToolCall `json:"tool_calls"`
				} `json:"message"`
			} `json:"choices"`
			Error *struct {
				Message string `json:"message"`
			} `json:"error"`
		}
		if _, _, err := relay.request("/v1/chat/completions", request, &completion); err != nil {
			return "", err
		}
		if completion.Error != nil && completion.Error.Message != "" {
			return "", fmt.Errorf("relay rejected chat request")
		}
		if len(completion.Choices) == 0 {
			return "", fmt.Errorf("relay returned no completion choices")
		}

		choiceMsg := completion.Choices[0].Message
		if len(choiceMsg.ToolCalls) == 0 {
			reply := strings.TrimSpace(choiceMsg.Content)
			if reply == "" {
				return "", fmt.Errorf("model returned an empty answer")
			}
			return reply, nil
		}

		messages = append(messages, chatMessage{
			Role:      "assistant",
			Content:   choiceMsg.Content,
			ToolCalls: choiceMsg.ToolCalls,
		})

		for _, tc := range choiceMsg.ToolCalls {
			toolResult := ExecuteDiscordTool(s, m, tc)
			messages = append(messages, chatMessage{
				Role:       "tool",
				Content:    toolResult,
				ToolCallID: tc.ID,
			})
		}
	}
	return "Maximum tool iterations reached.", nil
}
