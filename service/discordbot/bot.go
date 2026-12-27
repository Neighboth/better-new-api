package discordbot

import (
	"context"
	"fmt"
	"log"
	"net/http"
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

	historyMu   sync.RWMutex
	UserHistory map[string][]MessageHistory // "userID@channelID" -> messages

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
	if previous != next {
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
	return b.Session.Open()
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
			},
		},
		{
			Name:        "video",
			Description: "Yapay zeka ile video üretir; isteğe bağlı başlangıç karesi ekler",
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
				{Type: discordgo.ApplicationCommandOptionAttachment, Name: "reference", Description: "İsteğe bağlı referans görüntüsü"},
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

func (b *Bot) messageCreate(s *discordgo.Session, m *discordgo.MessageCreate) {
	if m == nil || m.Message == nil {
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

	settings := currentSettings()
	if !settings.Enabled {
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
	if content == "" {
		return
	}

	// A pending owner-panel challenge consumes the next DM before anything else,
	// so the typed password is never treated as a command or auto-reply prompt.
	if m.GuildID == "" && b.consumeOwnerAuthReply(s, m) {
		return
	}

	if settings.Prefix != "" && strings.HasPrefix(content, settings.Prefix) {
		b.handleCommand(s, m, settings)
		return
	}

	chatChannelID := settings.ChatChannelID
	if chatChannelID == "" {
		chatChannelID = settings.AutoReplyChannelID
	}
	if chatChannelID != "" && m.ChannelID == chatChannelID {
		b.handleAutoReply(s, m, settings)
	}
}

func (b *Bot) handleAutoReply(s *discordgo.Session, m *discordgo.MessageCreate, settings Settings) {
	relay, err := b.relayFor(m.Author.ID, settings)
	if err != nil {
		sendBotText(s, m.ChannelID, err.Error())
		return
	}
	b.historyMu.Lock()
	userKey := m.Author.ID + "@" + m.ChannelID
	cutoff := time.Now().Add(-30 * 24 * time.Hour)

	history := b.UserHistory[userKey][:0]
	for _, entry := range b.UserHistory[userKey] {
		if entry.Timestamp.After(cutoff) {
			history = append(history, entry)
		}
	}
	history = append(history, MessageHistory{Role: "user", Content: m.Content, Timestamp: time.Now(), AuthorID: m.Author.ID})
	b.UserHistory[userKey] = history
	history = append([]MessageHistory(nil), history...)
	b.historyMu.Unlock()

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
		_, _ = sendPanelReply(s, m.ChannelID, ref,
			textDisplay(" **Yanıt üretilemedi**\n"+err.Error()),
		)
		return
	}

	b.historyMu.Lock()
	b.UserHistory[userKey] = append(b.UserHistory[userKey], MessageHistory{
		Role:      "assistant",
		Content:   reply,
		Timestamp: time.Now(),
		AuthorID:  sessionUserID(s),
	})
	b.historyMu.Unlock()

	if _, err := sendPanelReply(s, m.ChannelID, ref,
		textDisplay(reply),
		separator(),
		textDisplay(fmt.Sprintf("_%s  %s_", settings.BotName, modelName)),
	); err != nil {
		log.Printf("Discord auto-reply could not be delivered: %v", err)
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
