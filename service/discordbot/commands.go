package discordbot

import (
	"fmt"
	"log"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/service"
	"github.com/QuantumNous/new-api/setting/system_setting"
	"github.com/bwmarrin/discordgo"
)

// parseMediaFlags extracts --quality/--duration/--ratio/--model/--start/--end
// from prefix-command arguments and returns the remaining prompt text.
func parseMediaFlags(args []string) (string, mediaOptions) {
	var opts mediaOptions
	var words []string
	for index := 0; index < len(args); index++ {
		token := args[index]
		key, value, hasValue := strings.Cut(token, "=")
		switch strings.ToLower(key) {
		case "--size":
			if !hasValue && index+1 < len(args) {
				index++
				value = args[index]
			}
			opts.size = strings.TrimSpace(value)
		case "--quality", "-q":
			if !hasValue && index+1 < len(args) {
				index++
				value = args[index]
				hasValue = true
			}
			if hasValue {
				opts.quality = strings.TrimSpace(value)
			}
		case "--ratio":
			if !hasValue && index+1 < len(args) {
				index++
				value = args[index]
				hasValue = true
			}
			if hasValue {
				opts.ratio = strings.TrimSpace(value)
			}
		case "--model":
			if !hasValue && index+1 < len(args) {
				index++
				value = args[index]
				hasValue = true
			}
			if hasValue {
				opts.model = strings.TrimSpace(value)
			}
		case "--duration":
			if !hasValue && index+1 < len(args) {
				index++
				value = args[index]
				hasValue = true
			}
			if hasValue {
				opts.durationSet = true
				opts.durationRaw = strings.TrimSpace(value)
				if seconds, err := strconv.Atoi(opts.durationRaw); err == nil && seconds > 0 {
					opts.duration = seconds
				} else {
					opts.durationInvalid = true
				}
			}
		case "--start":
			opts.startFlag = true
		case "--end":
			opts.endFlag = true
		default:
			words = append(words, token)
		}
	}
	return strings.Join(words, " "), opts
}

func (b *Bot) handleCommand(s *discordgo.Session, m *discordgo.MessageCreate, settings Settings) {
	trimmed := strings.TrimSpace(m.Content)
	if !strings.HasPrefix(trimmed, settings.Prefix) {
		return
	}
	args := strings.Fields(strings.TrimPrefix(trimmed, settings.Prefix))
	if len(args) == 0 {
		return
	}
	command := strings.ToLower(args[0])
	lang := NormalizeBotLanguage(settings.Language)
	switch command {
	case "help", "yardim", "yardım":
		sendBotText(s, m.ChannelID, commandHelp(settings, settings.Prefix))
	case "reset":
		b.resetHistory(m.Author.ID, m.ChannelID)
		sendBotText(s, m.ChannelID, botText(lang, "memory.reset_done"))
	case "models", "modeller":
		_, _ = sendPanel(s, m.ChannelID, b.modelsPanel(m.Author.ID)...)
	case "imagine", "resim":
		prompt, opts := parseMediaFlags(args[1:])
		modelName := settings.ImageModel
		if opts.model != "" {
			modelName = opts.model
		}
		model := service.FindMediaModel("image", modelName)
		_, _, refs, invalid := classifyAttachments(m.Attachments, model, false, false)
		input := mediaCommand{
			channel: m.ChannelID, guild: m.GuildID, user: m.Author.ID, username: m.Author.Username, prompt: prompt,
			kind: "image", options: opts, refs: refs, invalid: invalid,
			reference: m.Reference(), messageID: m.ID, lang: lang,
		}
		b.generateMedia(s, input, settings)
	case "video", "video-start", "video-start-frame", "video-baslat":
		prompt, opts := parseMediaFlags(args[1:])
		start := strings.HasPrefix(command, "video-") || opts.startFlag
		if strings.HasPrefix(command, "video-") {
			opts.startFlag = true
		}
		modelName := settings.VideoModel
		if opts.model != "" {
			modelName = opts.model
		}
		model := service.FindMediaModel("video", modelName)
		startRef, endRef, refs, invalid := classifyAttachments(m.Attachments, model, start, opts.endFlag)
		input := mediaCommand{
			channel: m.ChannelID, guild: m.GuildID, user: m.Author.ID, username: m.Author.Username, prompt: prompt,
			kind: "video", video: true, start: start, options: opts,
			startRef: startRef, endRef: endRef, refs: refs, invalid: invalid,
			reference: m.Reference(), messageID: m.ID, lang: lang,
		}
		b.generateMedia(s, input, settings)
	case "owner", "panel", "admin", "yonetim", "yönetim":
		b.handleOwnerPanelCommand(s, m)
	}
}

func sendBotText(s *discordgo.Session, channelID, text string) {
	_, _ = sendPanel(s, channelID, textDisplay(text))
}

func (b *Bot) resetHistory(userID, channelID string) {
	b.historyMu.Lock()
	delete(b.UserHistory, userID+"@"+channelID)
	if b.historyEpoch == nil {
		b.historyEpoch = make(map[string]uint64)
	}
	b.historyEpoch[userID+"@"+channelID]++
	for id, branch := range b.chatBranches {
		if branch.Owner == userID && branch.Channel == channelID {
			delete(b.chatBranches, id)
		}
	}
	b.historyMu.Unlock()
}

// historyTurns returns the number of user turns stored for one memory key.
func historyTurns(history []MessageHistory) int {
	turns := 0
	for _, entry := range history {
		if entry.Role == "user" {
			turns++
		}
	}
	return turns
}

func commandHelp(settings Settings, prefix string) string {
	lines := []string{
		fmt.Sprintf("**%s - Komut Listesi**", settings.BotName),
		inlineCode(prefix+"help") + " - Bu yardım panelini gösterir",
		inlineCode(prefix+"reset") + " - Bu kanaldaki sohbet hafızasını sıfırlar",
		inlineCode(prefix+"models") + " - Kullanılabilir AI modellerini listeler",
		inlineCode(prefix+"imagine <prompt> [--quality Q] [--ratio R]") + " - Görsel üretir",
		inlineCode(prefix+"video <prompt> [--quality Q] [--duration N] [--ratio R]") + " - Video üretir",
		inlineCode(prefix+"owner") + " - Yönetici kontrol panelini açar (DM)",
	}
	if prefix == "/" {
		lines = append(lines, "`/link` - Hesap bağlama bağlantısı ve kodu al")
		lines = append(lines, "`/video` - İlk kare için start_frame, son kare için end_frame ekleyin", "`/stats` - Sunucu ve bot istatistiklerini gösterir", "`/ping` - Bot yanıt süresini ölçer")
	} else {
		lines = append(lines, inlineCode(prefix+"video-start <prompt>")+" - İlk görüntüyü başlangıç karesi olarak kullanır")
	}
	return strings.Join(lines, "\n")
}

func (b *Bot) modelsPanel(discordID string) []discordgo.MessageComponent {
	lang := NormalizeBotLanguage(currentSettings().Language)
	client, err := b.relayFor(discordID, currentSettings())
	if err != nil {
		key := registerMessageEmbed("link.required", nil, nil)
		if err != errLinkRequired {
			key = registerMessageEmbed("error.models_failed", nil, nil)
		}
		data := map[string]string{"msg": "error.models_failed"}
		if err == errLinkRequired {
			data["msg"] = "link.required"
		}
		return renderEmbed(key, embedDescriptor{Kind: "msg", Data: data}, lang)
	}
	var response struct {
		Data []struct {
			ID string `json:"id"`
		} `json:"data"`
	}
	if _, _, err = client.request("/v1/models", nil, &response); err != nil {
		key := registerMessageEmbed("error.models_failed", nil, nil)
		return renderEmbed(key, embedDescriptor{Kind: "msg", Data: map[string]string{"msg": "error.models_failed"}}, lang)
	}
	names := make([]string, 0, len(response.Data))
	for _, item := range response.Data {
		if item.ID != "" {
			names = append(names, model.GetModelDisplayName(item.ID))
		}
	}
	sort.Strings(names)
	title := fmt.Sprintf("**Models (%d)**", len(names))
	return []discordgo.MessageComponent{textDisplay(title), separator(), textDisplay(bulletList(names, "No enabled model."))}
}

// findUserByDiscordID resolves a site user from a Discord snowflake. The model
// helper FillUserByDiscordId swallows its lookup error, so the query is repeated
// here to keep "not found" distinguishable from a database failure.
func findUserByDiscordID(discordUserID string) (*model.User, error) {
	if strings.TrimSpace(discordUserID) == "" {
		return nil, fmt.Errorf("discord hesabı belirtilmedi")
	}
	var user model.User
	if err := model.DB.Where("discord_id = ?", discordUserID).First(&user).Error; err != nil {
		return nil, err
	}
	return &user, nil
}

func (b *Bot) HandleInteraction(s *discordgo.Session, i *discordgo.InteractionCreate) {
	defer func() {
		if recovered := recover(); recovered != nil {
			log.Printf("Discord interaction handler panicked: %v", recovered)
			_ = s.InteractionRespond(i.Interaction, &discordgo.InteractionResponse{Type: discordgo.InteractionResponseDeferredMessageUpdate})
		}
	}()
	if !currentSettings().Enabled || i == nil || i.Interaction == nil {
		return
	}
	settings := currentSettings()
	if i.GuildID != "" && (strings.TrimSpace(settings.GuildID) == "" || i.GuildID != strings.TrimSpace(settings.GuildID)) {
		_ = respondPanel(s, i, textDisplay(botText(settings.Language, "guild.required")))
		return
	}
	switch i.Type {
	case discordgo.InteractionApplicationCommand:
		b.handleApplicationCommand(s, i)
		return
	case discordgo.InteractionMessageComponent:
		data := i.MessageComponentData()
		switch {
		case strings.HasPrefix(data.CustomID, languageOpenPrefix), strings.HasPrefix(data.CustomID, languagePickPrefix):
			b.handleLanguageComponent(s, i, data.CustomID)
			return
		case strings.HasPrefix(data.CustomID, memoryResetPrefix):
			b.handleMemoryReset(s, i, data.CustomID)
			return
		case strings.HasPrefix(data.CustomID, ownerPanelPrefix):
			b.handleOwnerPanelComponent(s, i, data)
			return
		case strings.HasPrefix(data.CustomID, "dv:"):
			b.handleVideoComponent(s, i, data.CustomID)
			return
		case strings.HasPrefix(data.CustomID, "dmw:"):
			b.handleMediaWizard(s, i, data)
			return
		case data.CustomID == "model_select" && len(data.Values) > 0:
			_ = respondPanel(s, i, b.modelsPanel(interactionUserID(i))...)
			return
		}
	case discordgo.InteractionModalSubmit:
		data := i.ModalSubmitData()
		if strings.HasPrefix(data.CustomID, ownerModalPrefix) {
			b.handleOwnerPanelModal(s, i, data)
			return
		}
	}
	_ = s.InteractionRespond(i.Interaction, &discordgo.InteractionResponse{Type: discordgo.InteractionResponseDeferredMessageUpdate})
}

// discordLinkPanel builds the ephemeral /link panel: a coloured embed-like
// container with the one-time code and a link button to the profile page. The
// code is submitted directly in the profile; it does not need another OAuth
// round trip.
func discordLinkPanel(userID, lang string) []discordgo.MessageComponent {
	lang = NormalizeBotLanguage(lang)
	fail := func() []discordgo.MessageComponent {
		data := map[string]string{"unavailable": "1"}
		key := registerEmbed("link", data)
		return renderEmbed(key, embedDescriptor{Kind: "link", Data: data}, lang)
	}
	base, err := url.Parse(strings.TrimSpace(system_setting.ServerAddress))
	if err != nil || base.Scheme != "https" || base.Hostname() == "" || base.User != nil ||
		(base.Path != "" && base.Path != "/") || base.RawQuery != "" || base.Fragment != "" ||
		!model.ValidDiscordID(userID) || !model.DiscordLinkEnabled() {
		return fail()
	}
	code, _, err := model.CreateAuthFlow(model.AuthFlowCreate{
		Purpose: model.AuthFlowPurposeDiscordLink, Provider: "discord", Intent: model.AuthFlowIntentBind,
		Payload: userID, ExpiresAt: time.Now().Add(5 * time.Minute),
	})
	if err != nil {
		return fail()
	}
	link := fmt.Sprintf("https://%s/profile#discord-link=%s", base.Host, code)
	data := map[string]string{"code": code, "url": link}
	key := registerEmbed("link", data)
	return renderEmbed(key, embedDescriptor{Kind: "link", Data: data}, lang)
}

func interactionStringOption(data discordgo.ApplicationCommandInteractionData, name string) (string, bool) {
	option := data.GetOption(name)
	if option == nil || option.Type != discordgo.ApplicationCommandOptionString {
		return "", false
	}
	value, ok := option.Value.(string)
	if !ok {
		return "", true
	}
	return strings.TrimSpace(value), true
}

func interactionIntOption(data discordgo.ApplicationCommandInteractionData, name string) (int, bool, bool) {
	option := data.GetOption(name)
	if option == nil {
		return 0, false, false
	}
	switch option.Type {
	case discordgo.ApplicationCommandOptionInteger:
		if value, ok := option.Value.(float64); ok {
			seconds := int(value)
			if seconds > 0 && float64(seconds) == value {
				return seconds, true, false
			}
		}
		return 0, true, true
	case discordgo.ApplicationCommandOptionString:
		if raw, ok := option.Value.(string); ok {
			if seconds, err := strconv.Atoi(strings.TrimSpace(raw)); err == nil && seconds > 0 {
				return seconds, true, false
			}
		}
		return 0, true, true
	}
	return 0, true, true
}

func (b *Bot) handleApplicationCommand(s *discordgo.Session, i *discordgo.InteractionCreate) {
	data := i.ApplicationCommandData()
	settings := currentSettings()
	lang := NormalizeBotLanguage(settings.Language)
	userID := interactionUserID(i)
	switch strings.ToLower(data.Name) {
	case "link":
		_ = respondPanel(s, i, discordLinkPanel(userID, lang)...)
	case "help":
		_ = respondPanel(s, i, textDisplay(commandHelp(settings, "/")))
	case "reset":
		b.resetHistory(userID, i.ChannelID)
		_ = respondPanel(s, i, textDisplay(botText(lang, "memory.reset_done")))
	case "models":
		_ = respondPanel(s, i, b.modelsPanel(userID)...)
	case "stats":
		guildName := "DM"
		memberCount := 0
		if i.GuildID != "" {
			if guild, err := s.GuildWithCounts(i.GuildID); err == nil {
				guildName = guild.Name
				memberCount = guild.ApproximateMemberCount
			}
		}
		statsText := fmt.Sprintf("📊 **Bot & Sunucu İstatistikleri**\n• Bot: `%s`\n• Konum: **%s** (Üye: %d)\n• Durum: 🟢 Çalışıyor\n• Modeller: `/models` ile listelenebilir", settings.BotName, guildName, memberCount)
		_ = respondPanel(s, i, textDisplay(statsText))
	case "ping":
		_ = respondPanel(s, i, textDisplay(fmt.Sprintf("🏓 **Pong!** Bot gecikmesi: `%dms`", s.HeartbeatLatency().Milliseconds())))
	case "imagine", "video":
		kind := "image"
		if data.Name == "video" {
			kind = "video"
		}
		prompt, _ := interactionStringOption(data, "prompt")
		modelName := settings.ImageModel
		if kind == "video" {
			modelName = settings.VideoModel
		}
		if name, present := interactionStringOption(data, "model"); present {
			modelName = name
		}
		model := service.FindMediaModel(kind, modelName)
		input := mediaCommand{
			user: userID, channel: i.ChannelID, guild: i.GuildID, interaction: i,
			prompt: prompt, kind: kind, video: kind == "video", lang: lang,
		}
		if i.Member != nil && i.Member.User != nil {
			input.username = i.Member.User.Username
		} else if i.User != nil {
			input.username = i.User.Username
		}
		if name, present := interactionStringOption(data, "model"); present {
			input.options.model = name
		}
		if size, present := interactionStringOption(data, "size"); present {
			input.options.size = size
		}
		if quality, present := interactionStringOption(data, "quality"); present {
			input.options.quality = quality
		}
		if ratio, present := interactionStringOption(data, "ratio"); present {
			input.options.ratio = ratio
		}
		if duration, present, invalid := interactionIntOption(data, "duration"); present {
			if invalid {
				input.options.durationInvalid = true
			} else {
				input.options.duration = duration
				input.options.durationSet = true
			}
		}
		if kind == "video" {
			if ref, present, invalid := refFromInteractionAttachment(data, "start_frame", model); present {
				if invalid {
					input.invalid = true
				} else {
					copied := ref
					input.startRef = &copied
					input.start = true
				}
			}
			if ref, present, invalid := refFromInteractionAttachment(data, "end_frame", model); present {
				if invalid {
					input.invalid = true
				} else {
					copied := ref
					input.endRef = &copied
				}
			}
		}
		for _, name := range []string{"reference", "reference_video", "reference_audio"} {
			ref, present, invalid := refFromInteractionAttachment(data, name, model)
			if !present {
				continue
			}
			if invalid {
				input.invalid = true
				continue
			}
			if ref.Kind == "video" && model != nil && !model.VideoReference {
				input.invalid = true
				continue
			}
			if ref.Kind == "audio" && model != nil && !model.AudioReference {
				input.invalid = true
				continue
			}
			if ref.Kind == "image" && model != nil && !model.ReferenceImage && kind == "video" {
				input.invalid = true
				continue
			}
			input.refs = append(input.refs, ref)
		}
		b.generateMedia(s, input, settings)
	case "owner", "panel", "admin":
		_ = respondPanel(s, i, textDisplay("🛡️ **Yönetici Paneli**\nYönetici kontrol panelini kullanmak için lütfen bota doğrudan özel mesaj (DM) üzerinden "+inlineCode(settings.Prefix+"owner")+" yazın."))
	default:
		_ = respondPanel(s, i, textDisplay("Bilinmeyen komut."))
	}
}

func videoInteractionInput(data discordgo.ApplicationCommandInteractionData) (prompt, startFrame string, hasStartFrame bool) {
	if option := data.GetOption("prompt"); option != nil && option.Type == discordgo.ApplicationCommandOptionString {
		value, _ := option.Value.(string)
		prompt = strings.TrimSpace(value)
	}
	startFrame, hasStartFrame = interactionImage(data, "start_frame")
	return
}

func interactionImage(data discordgo.ApplicationCommandInteractionData, name string) (string, bool) {
	option := data.GetOption(name)
	if option == nil {
		return "", false
	}
	id, ok := option.Value.(string)
	if !ok || option.Type != discordgo.ApplicationCommandOptionAttachment || data.Resolved == nil {
		return "", true
	}
	images := videoReferenceImageURLs([]*discordgo.MessageAttachment{data.Resolved.Attachments[id]})
	if len(images) == 0 {
		return "", true
	}
	return images[0], true
}
