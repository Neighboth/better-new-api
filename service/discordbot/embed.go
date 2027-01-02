package discordbot

import (
	"crypto/rand"
	"encoding/base64"
	"fmt"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/QuantumNous/new-api/model"
	"github.com/bwmarrin/discordgo"
)

// Every bot panel registers a small semantic descriptor in memory. The
// descriptor lets the "Change Language" button re-render the same panel in any
// of the eight site languages (ephemerally) long after the original send.
type embedDescriptor struct {
	Kind      string
	Data      map[string]string
	CreatedAt time.Time
}

var embedRegistry = struct {
	mu    sync.Mutex
	items map[string]embedDescriptor
}{items: make(map[string]embedDescriptor)}

const (
	embedRegistryLimit = 4096
	embedRegistryTTL   = 24 * time.Hour
)

func newEmbedKey() string {
	var buf [9]byte
	if _, err := rand.Read(buf[:]); err != nil {
		return strconv.FormatInt(time.Now().UnixNano(), 36)
	}
	return strings.TrimRight(base64.RawURLEncoding.EncodeToString(buf[:]), "=")
}

// registerEmbed stores a descriptor and returns its lookup key.
func registerEmbed(kind string, data map[string]string) string {
	key := newEmbedKey()
	copied := make(map[string]string, len(data))
	for k, v := range data {
		copied[k] = v
	}
	now := time.Now()
	embedRegistry.mu.Lock()
	defer embedRegistry.mu.Unlock()
	if len(embedRegistry.items) >= embedRegistryLimit {
		for id, item := range embedRegistry.items {
			if now.Sub(item.CreatedAt) > embedRegistryTTL || len(embedRegistry.items) >= embedRegistryLimit {
				delete(embedRegistry.items, id)
			}
		}
	}
	embedRegistry.items[key] = embedDescriptor{Kind: kind, Data: copied, CreatedAt: now}
	return key
}

func lookupEmbed(key string) (embedDescriptor, bool) {
	embedRegistry.mu.Lock()
	defer embedRegistry.mu.Unlock()
	item, ok := embedRegistry.items[key]
	if !ok || time.Since(item.CreatedAt) > embedRegistryTTL {
		if ok {
			delete(embedRegistry.items, key)
		}
		return embedDescriptor{}, false
	}
	return item, true
}

func modelDisplayName(modelID string) string {
	modelID = strings.TrimSpace(modelID)
	if modelID == "" {
		return "-"
	}
	if model.DB != nil && model.DB.Migrator().HasTable(&model.Model{}) {
		if name := strings.TrimSpace(model.GetModelDisplayName(modelID)); name != "" {
			return name
		}
	}
	return modelID
}

func footerText(lang, botName, modelID string, turn int) string {
	display := modelDisplayName(modelID)
	parts := make([]string, 0, 3)
	if strings.TrimSpace(botName) != "" {
		parts = append(parts, botName)
	}
	parts = append(parts, display)
	if turn > 0 {
		parts = append(parts, botText(lang, "footer.turn", strconv.Itoa(turn)))
	}
	return "-# " + strings.Join(parts, " • ")
}

func languageButton(key string, lang string) discordgo.Button {
	button := secondaryButton("dlang:open:"+key, botText(lang, "btn.change_language"))
	button.Emoji = &discordgo.ComponentEmoji{Name: "🌐"}
	return button
}

func languageRow(key, lang string) discordgo.ActionsRow {
	return actionRow(languageButton(key, lang))
}

// renderEmbed turns a registered descriptor into message components in the
// requested language. It is used both for the original panels and for the
// ephemeral translated copy.
func renderEmbed(key string, desc embedDescriptor, lang string) []discordgo.MessageComponent {
	lang = NormalizeBotLanguage(lang)
	data := desc.Data
	switch desc.Kind {
	case "chat":
		turn, _ := strconv.Atoi(data["turn"])
		components := []discordgo.MessageComponent{
			textDisplay(data["reply"]),
			separator(),
			textDisplay(footerText(lang, data["bot"], data["model"], turn)),
			actionRow(
				secondaryButton("dmemreset:"+data["owner"], botText(lang, "btn.reset_memory")),
				languageButton(key, lang),
			),
		}
		return components

	case "video_generating":
		lines := []string{
			fmt.Sprintf("<@%s> — %s", data["owner"], botText(lang, "video.generating_title")),
			"",
			field(botText(lang, "label.prompt"), data["prompt"]),
			field(botText(lang, "label.model"), modelDisplayName(data["model"])),
		}
		if q := strings.TrimSpace(data["quality"]); q != "" {
			lines = append(lines, field(botText(lang, "label.quality"), q))
		}
		if d := strings.TrimSpace(data["duration"]); d != "" {
			lines = append(lines, field(botText(lang, "label.duration"), d+"s"))
		}
		if r := strings.TrimSpace(data["ratio"]); r != "" {
			lines = append(lines, field(botText(lang, "label.ratio"), r))
		}
		lines = append(lines, field(botText(lang, "label.status"), botText(lang, "status.generating")))
		lines = append(lines, field(botText(lang, "label.progress"), botText(lang, "progress.waiting")))
		if data["anonymous"] == "1" {
			lines = append(lines, "-# "+botText(lang, "media.retention"))
		}
		return []discordgo.MessageComponent{
			textDisplay(strings.Join(lines, "\n")),
			separator(),
			languageRow(key, lang),
		}

	case "video_ready":
		lines := []string{
			fmt.Sprintf("<@%s> — **%s**", data["owner"], botText(lang, "video.ready_title")),
			"",
			field(botText(lang, "label.prompt"), data["prompt"]),
			field(botText(lang, "label.model"), modelDisplayName(data["model"])),
		}
		if q := strings.TrimSpace(data["quality"]); q != "" {
			lines = append(lines, field(botText(lang, "label.quality"), q))
		}
		if d := strings.TrimSpace(data["duration"]); d != "" {
			lines = append(lines, field(botText(lang, "label.duration"), d+"s"))
		}
		if r := strings.TrimSpace(data["ratio"]); r != "" {
			lines = append(lines, field(botText(lang, "label.ratio"), r))
		}
		if size := strings.TrimSpace(data["size"]); size != "" {
			lines = append(lines, field(botText(lang, "label.size"), size))
		}
		if data["toolarge"] == "1" {
			lines = append(lines, botText(lang, "video.large_note"))
		}
		if link := strings.TrimSpace(data["link"]); link != "" {
			label := botText(lang, "btn.open_video")
			if data["link_kind"] == "studio" {
				label = botText(lang, "btn.open_studio")
			}
			lines = append(lines, fmt.Sprintf("[%s](%s)", label, link))
		}
		rows := make([]discordgo.MessageComponent, 0, 2)
		if data["anonymous"] == "1" {
			lines = append(lines, "-# "+botText(lang, "media.retention"))
		}
		if itemID := strings.TrimSpace(data["item"]); itemID != "" {
			rows = append(rows, actionRow(
				dangerButton(fmt.Sprintf("dv:del:%s:%s", data["owner"], itemID), botText(lang, "btn.delete")),
				secondaryButton(fmt.Sprintf("dv:dm:%s:%s", data["owner"], itemID), botText(lang, "btn.send_dm")),
				languageButton(key, lang),
			))
		} else {
			rows = append(rows, languageRow(key, lang))
		}
		components := []discordgo.MessageComponent{textDisplay(strings.Join(lines, "\n")), separator()}
		components = append(components, rows...)
		if itemID := strings.TrimSpace(data["item"]); itemID != "" {
			components = append(components, textDisplay("-# "+botText(lang, "video.only_owner_hint", data["owner"])))
		}
		return components

	case "video_failed":
		lines := []string{
			fmt.Sprintf("<@%s> — **%s**", data["owner"], botText(lang, "video.failed_title")),
			"",
			field(botText(lang, "label.prompt"), data["prompt"]),
			field(botText(lang, "label.model"), modelDisplayName(data["model"])),
			"",
			mediaFailureText(lang, data),
		}
		return failurePanel(
			textDisplay(strings.Join(lines, "\n")),
			separator(),
			languageRow(key, lang),
		)

	case "image_ready", "image_failed":
		titleKey := "image.ready_title"
		statusKey := "status.ready"
		if desc.Kind == "image_failed" {
			titleKey = "image.failed_title"
			statusKey = "error.friendly"
		}
		lines := []string{
			fmt.Sprintf("<@%s> — **%s**", data["owner"], botText(lang, titleKey)),
			"",
			field(botText(lang, "label.prompt"), data["prompt"]),
			field(botText(lang, "label.model"), modelDisplayName(data["model"])),
		}
		if size := strings.TrimSpace(data["size"]); size != "" {
			lines = append(lines, field(botText(lang, "label.size"), size))
		}
		if desc.Kind == "image_failed" {
			lines = append(lines, mediaFailureText(lang, data))
		} else {
			lines = append(lines, field(botText(lang, "label.status"), botText(lang, statusKey)))
		}
		if data["anonymous"] == "1" {
			lines = append(lines, "-# "+botText(lang, "media.retention"))
		}
		components := []discordgo.MessageComponent{
			textDisplay(strings.Join(lines, "\n")),
			separator(),
			languageRow(key, lang),
		}
		if desc.Kind == "image_failed" {
			return failurePanel(components...)
		}
		if image := data["image"]; strings.HasPrefix(image, "attachment://") || strings.HasPrefix(image, "https://") {
			components = append([]discordgo.MessageComponent{&discordgo.MediaGallery{Items: []discordgo.MediaGalleryItem{{Media: discordgo.UnfurledMediaItem{URL: image}}}}}, components...)
		}
		return components

	case "instructions":
		titleKey := "guide.chat.title"
		switch data["kind"] {
		case "image":
			titleKey = "guide.image.title"
		case "video":
			titleKey = "guide.video.title"
		case "both":
			titleKey = "guide.both.title"
		case "chatimage":
			titleKey = "guide.image.title"
		}
		var body []string
		if data["chat"] == "1" {
			body = append(body, botText(lang, "guide.chat.body"))
		}
		if data["image"] == "1" {
			body = append(body, botText(lang, "guide.image.body", data["prefix"]))
		}
		if data["video"] == "1" {
			if data["video_enabled"] == "1" && strings.TrimSpace(data["video_model"]) != "" {
				body = append(body, botText(lang, "guide.video.body", data["prefix"]))
				if data["qualities"] != "" || data["durations"] != "" || data["ratios"] != "" {
					body = append(body, botText(lang, "video.settings_help", data["qualities"], data["durations"], data["ratios"]))
				}
			} else {
				body = append(body, botText(lang, "guide.video.disabled"))
			}
		}
		lines := []string{"## " + botText(lang, titleKey), ""}
		lines = append(lines, body...)
		return []discordgo.MessageComponent{
			textDisplay(strings.Join(lines, "\n")),
			separator(),
			languageRow(key, lang),
		}

	case "link":
		if data["unavailable"] == "1" {
			return []discordgo.MessageComponent{textDisplay(botText(lang, "link.unavailable")), separator(), languageRow(key, lang)}
		}
		return []discordgo.MessageComponent{
			textDisplay(botText(lang, "link.title")),
			textDisplay(botText(lang, "link.description")),
			textDisplay(botText(lang, "link.code_label") + "\n`" + data["code"] + "`"),
			actionRow(
				discordgo.Button{Style: discordgo.LinkButton, Label: botText(lang, "link.open_profile"), URL: data["url"]},
				languageButton(key, lang),
			),
		}

	case "msg":
		args := make([]any, 0, 3)
		for _, index := range []string{"arg1", "arg2", "arg3"} {
			if value, ok := data[index]; ok {
				args = append(args, value)
			}
		}
		text := botText(lang, data["msg"], args...)
		if header := strings.TrimSpace(data["header"]); header != "" {
			text = header + "\n" + text
		}
		components := []discordgo.MessageComponent{textDisplay(text), separator(), languageRow(key, lang)}
		if owner := strings.TrimSpace(data["owner"]); owner != "" && data["reset"] == "1" {
			components[len(components)-1] = actionRow(
				secondaryButton("dmemreset:"+owner, botText(lang, "btn.reset_memory")),
				languageButton(key, lang),
			)
		}
		if strings.HasPrefix(data["msg"], "error.") {
			return failurePanel(components...)
		}
		return components
	}
	return failurePanel(textDisplay(botText(lang, "error.friendly")), separator(), languageRow(key, lang))
}

// registerMessageEmbed registers a "msg" descriptor for a localized system
// message so it also gets the Change Language button.
func registerMessageEmbed(msgKey string, args []string, extra map[string]string) string {
	data := map[string]string{"msg": msgKey}
	for index, value := range args {
		if index < 3 {
			data[fmt.Sprintf("arg%d", index+1)] = value
		}
	}
	for key, value := range extra {
		data[key] = value
	}
	return registerEmbed("msg", data)
}

func selectPanel(messageKey string) discordgo.MessageComponent {
	return textDisplay(botText(currentSettings().Language, messageKey))
}
