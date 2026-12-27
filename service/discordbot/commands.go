package discordbot

import (
	"fmt"
	"net/url"
	"sort"
	"strings"
	"time"

	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/setting/system_setting"
	"github.com/bwmarrin/discordgo"
)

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
	switch command {
	case "help", "yardim", "yardım":
		sendBotText(s, m.ChannelID, commandHelp(settings, settings.Prefix))
	case "reset":
		b.resetHistory(m.Author.ID, m.ChannelID)
		sendBotText(s, m.ChannelID, "Sohbet hafızası sıfırlandı.\nYeni bir konuşmaya başlayabiliriz.")
	case "models", "modeller":
		_, _ = sendPanel(s, m.ChannelID, b.modelsPanel(m.Author.ID)...)
	case "imagine", "resim", "video", "video-start", "video-start-frame", "video-baslat":
		input := mediaCommand{channel: m.ChannelID, user: m.Author.ID, prompt: strings.Join(args[1:], " "), video: strings.HasPrefix(command, "video"), reference: m.Reference()}
		input.images = videoReferenceImageURLs(m.Attachments)
		input.start = strings.HasPrefix(command, "video-")
		if len(m.Attachments) != len(input.images) {
			input.invalid = true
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
	b.historyMu.Unlock()
}

func commandHelp(settings Settings, prefix string) string {
	lines := []string{
		fmt.Sprintf("**%s - Komut Listesi**", settings.BotName),
		inlineCode(prefix+"help") + " - Bu yardım panelini gösterir",
		inlineCode(prefix+"reset") + " - Bu kanaldaki sohbet hafızasını sıfırlar",
		inlineCode(prefix+"models") + " - Kullanılabilir AI modellerini listeler",
		inlineCode(prefix+"imagine <prompt> [reference]") + " - Görsel üretir",
		inlineCode(prefix+"video <prompt> [reference]") + " - Video üretir",
		inlineCode(prefix+"owner") + " - Yönetici kontrol panelini açar (DM)",
	}
	if prefix == "/" {
		lines = append(lines, "`/link` - Hesap bağlama bağlantısı ve kodu al")
		lines = append(lines, "`/video` - İlk kare için start_frame ekleyin", "`/stats` - Sunucu ve bot istatistiklerini gösterir", "`/ping` - Bot yanıt süresini ölçer")
	} else {
		lines = append(lines, inlineCode(prefix+"video-start <prompt>")+" - İlk görüntüyü başlangıç karesi olarak kullanır")
	}
	return strings.Join(lines, "\n")
}

func (b *Bot) modelsPanel(discordID string) []discordgo.MessageComponent {
	client, err := b.relayFor(discordID, currentSettings())
	if err != nil {
		return []discordgo.MessageComponent{textDisplay(err.Error())}
	}
	var response struct {
		Data []struct {
			ID string `json:"id"`
		} `json:"data"`
	}
	if _, _, err = client.request("/v1/models", nil, &response); err != nil {
		return []discordgo.MessageComponent{textDisplay("Modeller alınamadı:\n" + err.Error())}
	}
	names := make([]string, 0, len(response.Data))
	for _, item := range response.Data {
		if item.ID != "" {
			names = append(names, item.ID)
		}
	}
	sort.Strings(names)
	return []discordgo.MessageComponent{textDisplay(fmt.Sprintf("Kullanılabilir Modeller (%d)", len(names))), separator(), textDisplay(bulletList(names, "Etkin model yok."))}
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
	if !currentSettings().Enabled {
		return
	}
	switch i.Type {
	case discordgo.InteractionApplicationCommand:
		b.handleApplicationCommand(s, i)
		return
	case discordgo.InteractionMessageComponent:
		data := i.MessageComponentData()
		if strings.HasPrefix(data.CustomID, ownerPanelPrefix) {
			b.handleOwnerPanelComponent(s, i, data)
			return
		}
		if strings.HasPrefix(data.CustomID, "dv:") {
			b.handleVideoComponent(s, i, data.CustomID)
			return
		}
		if data.CustomID == "model_select" && len(data.Values) > 0 {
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
func discordLinkPanel(userID string) []discordgo.MessageComponent {
	const unavailable = "Ba?lant? olu?turulamad?. L?tfen daha sonra tekrar deneyin."
	base, err := url.Parse(strings.TrimSpace(system_setting.ServerAddress))
	if err != nil || base.Scheme != "https" || base.Hostname() == "" || base.User != nil ||
		(base.Path != "" && base.Path != "/") || base.RawQuery != "" || base.Fragment != "" ||
		!model.ValidDiscordID(userID) || !model.DiscordLinkEnabled() {
		return []discordgo.MessageComponent{textDisplay(unavailable)}
	}
	code, _, err := model.CreateAuthFlow(model.AuthFlowCreate{
		Purpose: model.AuthFlowPurposeDiscordLink, Provider: "discord", Intent: model.AuthFlowIntentBind,
		Payload: userID, ExpiresAt: time.Now().Add(5 * time.Minute),
	})
	if err != nil {
		return []discordgo.MessageComponent{textDisplay(unavailable)}
	}
	link := fmt.Sprintf("https://%s/profile#discord-link=%s", base.Host, code)
	return []discordgo.MessageComponent{
		textDisplay("## Discord Hesap Bağlama"),
		textDisplay("5 dakika içinde siteye giriş yap ve aşağıdaki kodu profilindeki Discord bağlama alanına gir. Kodu ve bağlantıyı paylaşma."),
		textDisplay("**Tek kullanımlık kod:**\n`" + code + "`"),
		actionRow(discordgo.Button{
			Style: discordgo.LinkButton,
			Label: "Site profilini aç",
			URL:   link,
		}),
	}
}

func (b *Bot) handleApplicationCommand(s *discordgo.Session, i *discordgo.InteractionCreate) {
	data := i.ApplicationCommandData()
	settings := currentSettings()
	userID := interactionUserID(i)
	switch strings.ToLower(data.Name) {
	case "link":
		_ = respondPanel(s, i, discordLinkPanel(userID)...)
	case "help":
		_ = respondPanel(s, i, textDisplay(commandHelp(settings, "/")))
	case "reset":
		b.resetHistory(userID, i.ChannelID)
		_ = respondPanel(s, i, textDisplay("Sohbet hafızası sıfırlandı.\nYeni bir konuşmaya başlayabiliriz."))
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
		prompt, frame, start := videoInteractionInput(data)
		input := mediaCommand{user: userID, channel: i.ChannelID, interaction: i, prompt: prompt, video: data.Name == "video", start: start}
		if start {
			input.invalid = frame == "" || !input.video
			input.images = append(input.images, frame)
		}
		if ref, present := interactionImage(data, "reference"); present {
			input.invalid = input.invalid || ref == ""
			input.images = append(input.images, ref)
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
