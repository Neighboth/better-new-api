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
	"github.com/bwmarrin/discordgo"
)

const discordInstructionMarker = "discordbot-instructions-v1"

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
	if settings.Enabled && (id == settings.ImageChannelID || id == settings.VideoChannelID || id == settings.ChatChannelID) {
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

func instructionEmbed(settings Settings, id string) *discordgo.MessageEmbed {
	var lines []string
	title := "Chat channel"
	if id == settings.ChatChannelID {
		lines = append(lines, "Send normal messages here to receive AI replies.")
	}
	if id == settings.ImageChannelID {
		title = "Image channel"
		lines = append(lines, fmt.Sprintf("Use `%simagine <prompt>` or `/imagine` to generate an image.", settings.Prefix))
	}
	if id == settings.VideoChannelID {
		title = "Video channel"
		if id == settings.ImageChannelID {
			title = "Image and video channel"
		}
		line := "Video generation is disabled."
		if settings.VideoEnabled && settings.VideoModel != "" {
			line = fmt.Sprintf("Use `%svideo <prompt>` with optional reference images. Use `%svideo-start <prompt>` with an image or `/video` with start_frame for a starting frame.", settings.Prefix, settings.Prefix)
		}
		lines = append(lines, line)
	}
	return &discordgo.MessageEmbed{Title: title, Description: strings.Join(lines, "\n") + "\n\n`" + discordInstructionMarker + "`", Color: settings.EmbedColor}
}

func isInstruction(m *discordgo.Message, botID, id string) bool {
	if m == nil || m.ID == "" || m.ChannelID != id || m.Author == nil || m.Author.ID != botID || m.WebhookID != "" || len(m.Embeds) != 1 || m.Embeds[0] == nil {
		return false
	}
	if _, err := strconv.ParseUint(m.ID, 10, 64); err != nil {
		return false
	}
	switch m.Embeds[0].Title {
	case "Chat channel", "Video channel", "Image channel", "Image and video channel":
		return strings.HasSuffix(m.Embeds[0].Description, "\n\n`"+discordInstructionMarker+"`")
	}
	return false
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
		sent, err := s.ChannelMessageSendComplex(id, &discordgo.MessageSend{Embeds: []*discordgo.MessageEmbed{desired}, AllowedMentions: &discordgo.MessageAllowedMentions{Parse: []discordgo.AllowedMentionType{}}}, options...)
		if err != nil {
			return err
		}
		if !isInstruction(sent, botID, id) {
			return errors.New("unconfirmed instruction send")
		}
		keep = sent.ID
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
