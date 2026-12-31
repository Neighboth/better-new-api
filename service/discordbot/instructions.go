package discordbot

import (
	"context"
	"errors"
	"fmt"
	"log"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/service"
	"github.com/bwmarrin/discordgo"
)

type instructionQueue struct {
	mu       sync.Mutex
	closed   bool
	channels map[string]*instructionJob
}

type instructionJob struct {
	timer          *time.Timer
	running, dirty bool
	next           time.Time
}

func (q *instructionQueue) close() {
	q.mu.Lock()
	defer q.mu.Unlock()
	q.closed = true
	for _, job := range q.channels {
		if job.timer != nil {
			job.timer.Stop()
		}
	}
}

func (b *Bot) ensurePinnedInstructionEmbeds(s *discordgo.Session, settings Settings) {
	if strings.TrimSpace(settings.GuildID) == "" {
		return
	}
	seen := make(map[string]bool)
	for _, id := range []string{settings.ChatChannelID, settings.ImageChannelID, settings.VideoChannelID} {
		if id == "" || seen[id] {
			continue
		}
		seen[id] = true
		b.refreshInstructions(s, id, false)
	}
}

// One timer and at most one in-flight reconciliation per configured channel.
// Messages arriving during a request coalesce into one trailing refresh.
func (b *Bot) refreshInstructions(s *discordgo.Session, id string, delay bool) {
	if _, err := strconv.ParseUint(id, 10, 64); err != nil {
		return
	}
	q := &b.instructions
	q.mu.Lock()
	if q.closed {
		q.mu.Unlock()
		return
	}
	if q.channels == nil {
		q.channels = make(map[string]*instructionJob)
	}
	job := q.channels[id]
	if job == nil {
		job = &instructionJob{}
		q.channels[id] = job
	}
	if job.running {
		job.dirty = true
		q.mu.Unlock()
		return
	}
	if job.timer != nil {
		q.mu.Unlock()
		return
	}
	wait := time.Until(job.next)
	if delay || wait > 0 {
		job.timer = time.AfterFunc(max(2*time.Second, wait), func() {
			q.mu.Lock()
			job.timer = nil
			q.mu.Unlock()
			b.refreshInstructions(s, id, false)
		})
		q.mu.Unlock()
		return
	}
	job.running = true
	q.mu.Unlock()

	settings := currentSettings()
	var err error
	if settings.Enabled && strings.TrimSpace(settings.GuildID) != "" && (id == settings.ImageChannelID || id == settings.VideoChannelID || id == settings.ChatChannelID) {
		ctx, cancel := context.WithTimeout(b.ctx, 30*time.Second)
		err = reconcileInstruction(ctx, s, id, settings)
		cancel()
	}
	interval := 15 * time.Second
	if err != nil {
		interval = 5 * time.Minute
		log.Printf("Discord instruction update deferred for channel %s: %T", id, err)
	}
	q.mu.Lock()
	job.next = time.Now().Add(interval)
	job.running = false
	dirty := job.dirty
	job.dirty = false
	q.mu.Unlock()
	if dirty {
		b.refreshInstructions(s, id, true)
	}
}

// instructionDescriptorData captures the channel's guide in a
// language-independent form so the "Change Language" button can re-render it.
func instructionDescriptorData(settings Settings, id string) map[string]string {
	data := map[string]string{
		"prefix":        settings.Prefix,
		"video_enabled": "0",
		"video_model":   settings.VideoModel,
	}
	if id == settings.ChatChannelID {
		data["chat"] = "1"
	}
	if id == settings.ImageChannelID {
		data["image"] = "1"
	}
	if id == settings.VideoChannelID {
		data["video"] = "1"
		if settings.VideoEnabled && strings.TrimSpace(settings.VideoModel) != "" {
			data["video_enabled"] = "1"
			if model := service.FindMediaModel("video", settings.VideoModel); model != nil {
				qualities := make([]string, 0, len(model.Qualities))
				qualities = append(qualities, model.Qualities...)
				durations := make([]string, 0, len(model.Durations))
				for _, d := range model.Durations {
					durations = append(durations, fmt.Sprintf("%d", d))
				}
				data["qualities"] = strings.Join(qualities, ", ")
				data["durations"] = strings.Join(durations, ", ")
				data["ratios"] = strings.Join(model.Ratios, ", ")
			}
		}
	}
	switch {
	case data["chat"] == "1" && data["image"] == "1" && data["video"] == "1":
		data["kind"] = "both"
	case data["image"] == "1" && data["video"] == "1":
		data["kind"] = "both"
	case data["video"] == "1":
		data["kind"] = "video"
	case data["image"] == "1":
		data["kind"] = "image"
	default:
		data["kind"] = "chat"
	}
	return data
}

func instructionEmbed(settings Settings, id string) *discordgo.MessageEmbed {
	lang := NormalizeBotLanguage(settings.Language)
	data := instructionDescriptorData(settings, id)
	titleKey := "guide.chat.title"
	switch data["kind"] {
	case "image":
		titleKey = "guide.image.title"
	case "video":
		titleKey = "guide.video.title"
	case "both":
		titleKey = "guide.both.title"
	}
	var body []string
	if data["chat"] == "1" {
		body = append(body, botText(lang, "guide.chat.body"))
	}
	if data["image"] == "1" {
		body = append(body, botText(lang, "guide.image.body", settings.Prefix))
	}
	if data["video"] == "1" {
		if data["video_enabled"] == "1" {
			body = append(body, botText(lang, "guide.video.body", settings.Prefix))
			if data["qualities"] != "" || data["durations"] != "" || data["ratios"] != "" {
				body = append(body, botText(lang, "video.settings_help", data["qualities"], data["durations"], data["ratios"]))
			}
		} else {
			body = append(body, botText(lang, "guide.video.disabled"))
		}
	}
	// The marker is zero-width and invisible; it never appears in the visible
	// guide text ("discordbot-instructions-v1" was removed from the UI).
	return &discordgo.MessageEmbed{
		Title:       botText(lang, titleKey),
		Description: strings.TrimRight(strings.Join(body, "\n"), "\n ") + instructionMessageMarker,
		Color:       settings.EmbedColor,
	}
}

func isInstruction(m *discordgo.Message, botID, id string) bool {
	if m == nil || m.ID == "" || m.ChannelID != id || m.Author == nil || m.Author.ID != botID || m.WebhookID != "" || len(m.Embeds) != 1 || m.Embeds[0] == nil {
		return false
	}
	if _, err := strconv.ParseUint(m.ID, 10, 64); err != nil {
		return false
	}
	description := m.Embeds[0].Description
	// New guides carry the invisible marker; legacy pins carry the old visible
	// marker so they are still recognised, replaced and cleaned up.
	return strings.HasSuffix(description, instructionMessageMarker) || strings.HasSuffix(description, "\n\n`"+legacyInstructionMarker+"`")
}

func instructionComponents(settings Settings, id string, lang string) []discordgo.MessageComponent {
	data := instructionDescriptorData(settings, id)
	key := registerEmbed("instructions", data)
	return []discordgo.MessageComponent{actionRow(languageButton(key, lang))}
}

func instructionMessageComponents(embed *discordgo.MessageEmbed, settings Settings, id, lang string) []discordgo.MessageComponent {
	data := instructionDescriptorData(settings, id)
	// Reuse the guide's own language for the button label.
	if lang == "" {
		lang = NormalizeBotLanguage(settings.Language)
	}
	key := registerEmbed("instructions", data)
	_ = embed
	return []discordgo.MessageComponent{actionRow(languageButton(key, lang))}
}

// discordgo v0.29 only exposes the deprecated /pins endpoint, which silently
// omits older pins. Never create a second guide on a partial or malformed read.
func readInstructionPins(s *discordgo.Session, id, botID string, options ...discordgo.RequestOption) (map[string]bool, error) {
	pins := make(map[string]bool)
	path := discordgo.EndpointChannelMessages(id) + "/pins"
	before := ""
	for page := 0; page < 10; page++ {
		var result struct {
			Items []struct {
				PinnedAt string             `json:"pinned_at"`
				Message  *discordgo.Message `json:"message"`
			} `json:"items"`
			More *bool `json:"has_more"`
		}
		raw, err := s.RequestWithBucketID("GET", path+"?limit=50"+before, nil, path, options...)
		if err != nil {
			return nil, err
		}
		if common.Unmarshal(raw, &result) != nil || result.Items == nil || result.More == nil {
			return nil, errors.New("invalid pin list")
		}
		for _, item := range result.Items {
			if item.Message == nil || item.Message.ID == "" || item.Message.ChannelID != id || item.Message.Author == nil {
				return nil, errors.New("incomplete pin")
			}
			if isInstruction(item.Message, botID, id) {
				pins[item.Message.ID] = true
			}
		}
		if !*result.More {
			return pins, nil
		}
		if len(result.Items) == 0 {
			break
		}
		cursor := result.Items[len(result.Items)-1].PinnedAt
		if cursor == "" || before == "&before="+url.QueryEscape(cursor) {
			break
		}
		before = "&before=" + url.QueryEscape(cursor)
	}
	return nil, errors.New("incomplete pin list")
}

func reconcileInstruction(ctx context.Context, s *discordgo.Session, id string, settings Settings) error {
	if strings.TrimSpace(settings.GuildID) == "" {
		return errors.New("Discord guild required")
	}
	channel, err := s.State.Channel(id)
	if err != nil {
		channel, err = s.Channel(id, discordgo.WithContext(ctx))
	}
	if err != nil || channel == nil || channel.GuildID != strings.TrimSpace(settings.GuildID) {
		return errors.New("Discord channel is outside the configured guild")
	}
	options := []discordgo.RequestOption{discordgo.WithContext(ctx), discordgo.WithRetryOnRatelimit(false), discordgo.WithRestRetries(0)}
	botID := sessionUserID(s)
	if botID == "" {
		return errors.New("Discord session unavailable")
	}
	// Discord returns an empty list without READ_MESSAGE_HISTORY. Check before
	// interpreting an empty result as permission to create a new message.
	permissions, err := s.UserChannelPermissions(botID, id, options...)
	if err != nil {
		return err
	}
	const pinMessages = 1 << 51
	const required = discordgo.PermissionViewChannel | discordgo.PermissionReadMessageHistory | discordgo.PermissionSendMessages | discordgo.PermissionEmbedLinks | pinMessages
	if permissions&discordgo.PermissionAdministrator == 0 && permissions&required != required {
		return errors.New("missing instruction permissions")
	}
	pins, err := readInstructionPins(s, id, botID, options...)
	if err != nil {
		return err
	}
	if id != settings.ImageChannelID && id != settings.VideoChannelID && len(pins) > 0 {
		return nil
	}
	latest, err := s.ChannelMessages(id, 20, "", "", "", options...)
	if err != nil {
		return err
	}
	if latest == nil || (len(latest) == 0 && len(pins) > 0) {
		return errors.New("incomplete channel history")
	}
	lang := NormalizeBotLanguage(settings.Language)
	desired := instructionEmbed(settings, id)
	var keep string
	first := true
	stale := make(map[string]bool)
	for _, m := range latest {
		if m == nil || m.ID == "" || m.ChannelID != id {
			return errors.New("invalid channel history")
		}
		if m.Type == discordgo.MessageTypeChannelPinnedMessage {
			continue
		}
		if isInstruction(m, botID, id) {
			embed := m.Embeds[0]
			if first && embed.Title == desired.Title && embed.Description == desired.Description && embed.Color == desired.Color {
				keep = m.ID
			}
			stale[m.ID] = true
		}
		first = false
	}
	for key := range pins {
		stale[key] = true
	}
	if keep == "" {
		sent, err := s.ChannelMessageSendComplex(id, &discordgo.MessageSend{
			Embeds:          []*discordgo.MessageEmbed{desired},
			Components:      instructionMessageComponents(desired, settings, id, lang),
			AllowedMentions: &discordgo.MessageAllowedMentions{Parse: []discordgo.AllowedMentionType{}},
		}, options...)
		if err != nil {
			return err
		}
		if !isInstruction(sent, botID, id) {
			return errors.New("unconfirmed instruction send")
		}
		keep = sent.ID
	} else {
		// The language button key lives in memory and changes across restarts;
		// refresh the components on the kept guide so the button keeps working.
		rows := instructionMessageComponents(desired, settings, id, lang)
		_, _ = s.ChannelMessageEditComplex(&discordgo.MessageEdit{
			ID:         keep,
			Channel:    id,
			Components: &rows,
		}, options...)
	}
	// On an uncertain PUT, leave the prior pin intact. A subsequent lookup can
	// adopt an unpinned send rather than posting it a second time.
	if !pins[keep] {
		path := discordgo.EndpointChannelMessages(id) + "/pins/"
		if _, err = s.RequestWithBucketID("PUT", path+keep, nil, path, options...); err != nil {
			return err
		}
	}
	delete(stale, keep)
	removed := 0
	for key := range stale {
		if removed >= 3 {
			return errors.New("instruction cleanup deferred")
		}
		if err = s.ChannelMessageDelete(id, key, options...); err != nil {
			return err
		}
		removed++
	}
	return nil
}
