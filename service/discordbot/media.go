package discordbot

import (
	"bytes"
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf16"

	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/relaykit/dto"
	"github.com/QuantumNous/new-api/service"
	"github.com/QuantumNous/new-api/setting/operation_setting"
	"github.com/QuantumNous/new-api/setting/system_setting"
	"github.com/bwmarrin/discordgo"
)

// discordVideoUploadLimitBytes is the conservative Discord upload limit for
// messages (non-boosted servers). Larger files are linked instead of attached.
const discordVideoUploadLimitBytes = 8 << 20

var publicTaskID = regexp.MustCompile(`^task_[a-zA-Z0-9_-]{1,128}$`)
var mediaSlots = make(chan struct{}, 4)

// botError is a localized user-facing validation error. Error() renders the
// English text; localizedError renders the configured bot language.
type botError struct {
	Key  string
	Args []any
}

func (e *botError) Error() string {
	if e == nil {
		return ""
	}
	return botText("en", e.Key, e.Args...)
}

func newBotError(key string, args ...any) error {
	return &botError{Key: key, Args: args}
}

// localizedError returns the localized form of a known validation error and a
// friendly generic message for everything else, so internal relay/provider
// errors never reach Discord users.
func localizedError(lang string, err error) string {
	var be *botError
	if errors.As(err, &be) {
		return botText(lang, be.Key, be.Args...)
	}
	if errors.Is(err, errLinkRequired) {
		return botText(lang, "link.required")
	}
	return botText(lang, "error.friendly")
}

// mediaRef is one Discord attachment used as a start/end frame or reference.
type mediaRef struct {
	URL    string
	Format string // lowercase extension without dot (png, mp4, mp3, ...)
	Kind   string // image | audio | video
	Name   string
}

type mediaOptions struct {
	model           string
	quality         string
	ratio           string
	size            string
	duration        int
	durationSet     bool
	durationInvalid bool
	durationRaw     string
	startFlag       bool
	endFlag         bool
}

type mediaCommand struct {
	channel, guild, user, prompt string
	username                     string
	relay                        *localRelay
	media                        *model.DiscordMedia
	kind                         string // "video" or "image"
	video                        bool
	start                        bool // legacy !video-start
	invalid                      bool
	options                      mediaOptions
	startRef                     *mediaRef
	endRef                       *mediaRef
	refs                         []mediaRef
	interaction                  *discordgo.InteractionCreate
	reference                    *discordgo.MessageReference
	messageID                    string
	lang                         string
	wizardConfirmed              bool
	// resolved options filled by validate
	resolved resolvedMedia
}

type resolvedMedia struct {
	model         *operation_setting.MediaModel
	duration      int
	durationSet   bool
	quality       string
	ratio         string
	size          string
	promptLimit   int
	maxImages     int
	maxAudio      int
	maxVideo      int
	maxTotal      int
	maxWeighted   bool
	resolvedValid bool
}

type mediaOutput struct {
	data        []byte
	name        string
	contentType string
	publicURL   string
	taskID      string
	accountID   int
}

func (o *mediaOutput) size() int64 {
	if o == nil {
		return 0
	}
	return int64(len(o.data))
}

func (o *mediaOutput) discordFile() *discordgo.File {
	if o == nil {
		return nil
	}
	return &discordgo.File{Name: o.name, ContentType: o.contentType, Reader: bytes.NewReader(o.data)}
}

// generationQueue serializes generations per billing account and tracks which
// Discord users/channels currently have an active generation.
type generationQueue struct {
	mu            sync.Mutex
	locks         map[string]chan struct{}
	userActive    map[string]int
	channelActive map[string]int
}

func newGenerationQueue() *generationQueue {
	return &generationQueue{
		locks:         make(map[string]chan struct{}),
		userActive:    make(map[string]int),
		channelActive: make(map[string]int),
	}
}

var generations = newGenerationQueue()

// acquire reserves the Discord user before waiting for the billing account.
// A duplicate user is rejected immediately, including while its first job waits.
func (q *generationQueue) acquire(ctx context.Context, key, discordUser, channelID string) (bool, func(), bool) {
	q.mu.Lock()
	if ctx.Err() != nil || q.userActive[discordUser] > 0 {
		q.mu.Unlock()
		return false, nil, false
	}
	q.userActive[discordUser]++
	q.channelActive[channelID]++
	ch := q.locks[key]
	if ch == nil {
		ch = make(chan struct{}, 1)
		q.locks[key] = ch
	}
	q.mu.Unlock()
	clearReservation := func() {
		q.mu.Lock()
		delete(q.userActive, discordUser)
		q.channelActive[channelID]--
		if q.channelActive[channelID] == 0 {
			delete(q.channelActive, channelID)
		}
		q.mu.Unlock()
	}
	waited := false
	select {
	case ch <- struct{}{}:
	default:
		waited = true
		select {
		case ch <- struct{}{}:
		case <-ctx.Done():
			clearReservation()
			return false, nil, false
		}
	}
	var once sync.Once
	release := func() {
		once.Do(func() {
			clearReservation()
			<-ch
		})
	}
	return waited, release, true
}

func (q *generationQueue) userBusy(discordUser string) bool {
	q.mu.Lock()
	defer q.mu.Unlock()
	return q.userActive[discordUser] > 0
}

func (q *generationQueue) channelBusy(channelID string) bool {
	q.mu.Lock()
	defer q.mu.Unlock()
	return q.channelActive[channelID] > 0
}

func (m mediaCommand) guildID() string {
	if m.guild != "" {
		return m.guild
	}
	if m.interaction != nil {
		return m.interaction.GuildID
	}
	if m.reference != nil {
		return m.reference.GuildID
	}
	return ""
}

func mediaKindForChannel(settings Settings, channelID string) string {
	if channelID == "" {
		return ""
	}
	if channelID == settings.VideoChannelID && settings.VideoEnabled && settings.VideoModel != "" {
		return "video"
	}
	if channelID == settings.ImageChannelID && settings.ImageChannelID != settings.VideoChannelID {
		return "image"
	}
	if channelID == settings.ImageChannelID && settings.ImageModel != "" {
		return "image"
	}
	return ""
}

func (m mediaCommand) modelName(settings Settings) string {
	if strings.TrimSpace(m.options.model) != "" {
		return strings.TrimSpace(m.options.model)
	}
	if m.video {
		return strings.TrimSpace(settings.VideoModel)
	}
	return strings.TrimSpace(settings.ImageModel)
}

func (m mediaCommand) language(settings Settings) string {
	if strings.TrimSpace(m.lang) != "" {
		return NormalizeBotLanguage(m.lang)
	}
	return NormalizeBotLanguage(settings.Language)
}

func modelPromptLength(prompt string) int {
	return len(utf16.Encode([]rune(prompt)))
}

func allowedInts(values []int) string {
	parts := make([]string, 0, len(values))
	for _, value := range values {
		parts = append(parts, fmt.Sprintf("%d", value))
	}
	return strings.Join(parts, ", ")
}

func containsIntFold(list []int, want int) bool {
	for _, value := range list {
		if value == want {
			return true
		}
	}
	return false
}

func containsStringFold(list []string, want string) bool {
	want = strings.TrimSpace(strings.ToLower(want))
	for _, value := range list {
		if strings.ToLower(strings.TrimSpace(value)) == want {
			return true
		}
	}
	return false
}

func (m mediaCommand) refCounts() (images, audios, videos int) {
	for _, ref := range m.refs {
		switch ref.Kind {
		case "audio":
			audios++
		case "video":
			videos++
		default:
			images++
		}
	}
	return
}

// resolve validates the requested options against the configured Studio media
// model rules and records the resolved settings on the command.
func (m *mediaCommand) resolve(settings Settings) (resolvedMedia, error) {
	modelName := m.modelName(settings)
	resolved := resolvedMedia{
		model:       service.FindMediaModel(m.kind, modelName),
		promptLimit: service.DefaultStudioPromptMaxLength,
	}
	images, audios, videos := m.refCounts()
	counts := service.StudioReferenceCounts{Images: images, Audio: audios, Video: videos}
	if resolved.model == nil {
		if len(configuredMediaModels(m.kind)) > 0 || (m.options.model != "" && m.modelName(settings) != configuredMediaName(m.kind, settings)) {
			return resolved, newBotError("model.unavailable")
		}
		// Unconfigured catalog model: only the legacy bounds apply.
		resolved.maxImages = 10
		resolved.maxAudio = 0
		resolved.maxVideo = 0
		resolved.quality = strings.TrimSpace(m.options.quality)
		resolved.ratio = strings.TrimSpace(m.options.ratio)
		resolved.duration = m.options.duration
		resolved.durationSet = m.options.durationSet
		return resolved, nil
	}
	qualityInput := strings.TrimSpace(m.options.quality)
	ratioInput := strings.TrimSpace(m.options.ratio)
	if qualityInput == "" {
		qualityInput = resolved.model.DefaultQuality
	}
	if ratioInput == "" {
		ratioInput = resolved.model.DefaultRatio
	}
	durationSet := m.options.duration > 0
	if !durationSet && resolved.model.DefaultDuration > 0 {
		durationSet = true
	}
	resolved.duration = m.options.duration
	if resolved.duration <= 0 && resolved.model.DefaultDuration > 0 {
		resolved.duration = resolved.model.DefaultDuration
	}
	resolved.durationSet = durationSet
	effective := service.ResolveEffectiveStudioModel(*resolved.model, resolved.duration, durationSet, qualityInput, ratioInput, counts)
	resolved.promptLimit = effective.MaxPromptLength
	if resolved.promptLimit <= 0 {
		resolved.promptLimit = service.DefaultStudioPromptMaxLength
	}
	resolved.maxImages = effective.MaxReferenceImages
	resolved.maxAudio = effective.MaxAudioReferences
	resolved.maxVideo = effective.MaxVideoReferences
	resolved.maxTotal = effective.MaxTotalReferences
	if m.video {
		if len(effective.Durations) > 0 {
			allowed := allowedInts(effective.Durations)
			if m.options.durationInvalid {
				return resolved, newBotError("duration.invalid", m.options.durationRaw, allowed)
			}
			if !durationSet || !containsIntFold(effective.Durations, resolved.duration) {
				if m.options.durationSet {
					return resolved, newBotError("duration.invalid", m.options.duration, allowed)
				}
				return resolved, newBotError("duration.required", allowed)
			}
		} else if m.options.durationInvalid {
			return resolved, newBotError("duration.invalid", m.options.durationRaw, "-")
		}
		if len(effective.Qualities) > 0 {
			allowed := strings.Join(effective.Qualities, ", ")
			if strings.TrimSpace(m.options.quality) == "" && strings.TrimSpace(resolved.model.DefaultQuality) == "" {
				return resolved, newBotError("quality.required", allowed)
			}
			if !containsStringFold(effective.Qualities, qualityInput) {
				if strings.TrimSpace(m.options.quality) != "" {
					return resolved, newBotError("quality.invalid", strings.TrimSpace(m.options.quality), allowed)
				}
				return resolved, newBotError("quality.required", allowed)
			}
		}
		if len(effective.Ratios) > 0 {
			allowed := strings.Join(effective.Ratios, ", ")
			if strings.TrimSpace(m.options.ratio) == "" && strings.TrimSpace(resolved.model.DefaultRatio) == "" {
				return resolved, newBotError("ratio.required", allowed)
			}
			if !containsStringFold(effective.Ratios, ratioInput) {
				if strings.TrimSpace(m.options.ratio) != "" {
					return resolved, newBotError("ratio.invalid", strings.TrimSpace(m.options.ratio), allowed)
				}
				return resolved, newBotError("ratio.required", allowed)
			}
		}
	} else {
		if len(effective.Qualities) > 0 {
			allowed := strings.Join(effective.Qualities, ", ")
			if strings.TrimSpace(m.options.quality) == "" && strings.TrimSpace(resolved.model.DefaultQuality) == "" {
				return resolved, newBotError("quality.required", allowed)
			}
			if !containsStringFold(effective.Qualities, qualityInput) {
				if strings.TrimSpace(m.options.quality) != "" {
					return resolved, newBotError("quality.invalid", strings.TrimSpace(m.options.quality), allowed)
				}
				return resolved, newBotError("quality.required", allowed)
			}
		}
	}
	if len(resolved.model.Ratios) > 0 && !containsStringFold(effective.Ratios, ratioInput) {
		return resolved, newBotError("ratio.required", strings.Join(effective.Ratios, ", "))
	}
	if len(resolved.model.Qualities) > 0 && !containsStringFold(effective.Qualities, qualityInput) {
		return resolved, newBotError("quality.required", strings.Join(effective.Qualities, ", "))
	}
	if m.video && len(resolved.model.Durations) > 0 && !containsIntFold(effective.Durations, resolved.duration) {
		return resolved, newBotError("duration.required", allowedInts(effective.Durations))
	}
	if images > effective.MaxReferenceImages || audios > effective.MaxAudioReferences || videos > effective.MaxVideoReferences || !effective.ReferenceBudgetAllows(counts) {
		return resolved, newBotError("references.too_many", effective.MaxReferenceImages, effective.MaxAudioReferences, effective.MaxVideoReferences)
	}
	resolved.quality = qualityInput
	resolved.ratio = ratioInput
	resolved.size = strings.TrimSpace(resolved.model.DefaultSize)
	if m.options.size != "" {
		resolved.size = m.options.size
	}
	if len(resolved.model.Sizes) > 0 && !containsStringFold(resolved.model.Sizes, resolved.size) {
		return resolved, newBotError("wizard.invalid")
	}
	resolved.resolvedValid = true
	return resolved, nil
}

func (m *mediaCommand) validateContext(settings Settings) error {
	switch {
	case !settings.Enabled || m.user == "":
		return newBotError("error.friendly")
	case strings.TrimSpace(settings.GuildID) == "" || m.guildID() != strings.TrimSpace(settings.GuildID):
		return newBotError("guild.required")
	case m.video && (settings.VideoChannelID == "" || settings.VideoChannelID != m.channel):
		return newBotError("video.channel_only")
	case !m.video && (settings.ImageChannelID == "" || settings.ImageChannelID != m.channel):
		return newBotError("image.channel_only")
	case m.video && !settings.VideoEnabled:
		return newBotError("video.disabled")
	case m.video && len(wizardModels(m.kind, settings)) == 0:
		return newBotError("video.no_model")
	case !m.video && len(wizardModels(m.kind, settings)) == 0:
		return newBotError("image.no_model")
	case strings.TrimSpace(m.prompt) == "":
		return newBotError("prompt.required")
	case m.invalid:
		return newBotError("attachments.invalid")
	}
	return nil
}

func (m *mediaCommand) validate(settings Settings) error {
	if err := m.validateContext(settings); err != nil {
		return err
	}
	resolved, err := m.resolve(settings)
	if err != nil {
		return err
	}
	if modelPromptLength(m.prompt) > resolved.promptLimit {
		return newBotError("prompt.too_long", resolved.promptLimit)
	}
	if resolved.model == nil {
		images, audios, videos := m.refCounts()
		if images > 10 || audios > 0 || videos > 0 {
			return newBotError("attachments.invalid")
		}
	}
	if m.video && m.start && m.startRef == nil && m.options.startFlag {
		return newBotError("attachments.invalid")
	}
	if m.start && m.startRef == nil && len(m.refs) == 0 && m.endRef == nil {
		return newBotError("attachments.invalid")
	}
	for _, ref := range append(append([]mediaRef{}, m.refs...), optionalRefs(m.startRef, m.endRef)...) {
		if resolved.model != nil && !resolved.model.ReferenceFileLimits.AllowsFormat(ref.Format) {
			return newBotError("attachments.invalid")
		}
		u, parseErr := url.Parse(ref.URL)
		if parseErr != nil || u.Scheme != "https" || u.User != nil || (u.Host != "cdn.discordapp.com" && u.Host != "media.discordapp.net") || !strings.HasPrefix(u.Path, "/attachments/") {
			return newBotError("attachments.invalid")
		}
	}
	if resolved.model != nil && ((m.startRef != nil || m.endRef != nil) && !resolved.model.ReferenceImage || resolved.model.EditMode == "only" && len(m.refs) == 0) {
		return newBotError("attachments.invalid")
	}
	m.resolved = resolved
	return nil
}

func optionalRefs(refs ...*mediaRef) []mediaRef {
	out := make([]mediaRef, 0, len(refs))
	for _, ref := range refs {
		if ref != nil {
			out = append(out, *ref)
		}
	}
	return out
}

func (b *Bot) roleAllowedFor(s *discordgo.Session, guildID, userID, kind string, settings Settings) bool {
	if kind != "dm" && (strings.TrimSpace(settings.GuildID) == "" || guildID != strings.TrimSpace(settings.GuildID)) {
		return false
	}
	var allowed []string
	switch kind {
	case "chat":
		allowed = settings.ChatRoleIDs
	case "video":
		allowed = settings.VideoRoleIDs
	case "image":
		allowed = settings.ImageRoleIDs
	case "dm":
		allowed = settings.DMRoleIDs
	default:
		return true
	}
	if len(allowed) == 0 {
		return true
	}
	gid := strings.TrimSpace(guildID)
	if gid == "" {
		gid = strings.TrimSpace(settings.GuildID)
	}
	if gid == "" {
		return false
	}
	var roles []string
	if guild, err := s.State.Guild(gid); err == nil && guild != nil {
		for _, member := range guild.Members {
			if member != nil && member.User != nil && member.User.ID == userID {
				roles = member.Roles
				break
			}
		}
	}
	if roles == nil {
		if member, err := s.GuildMember(gid, userID); err == nil && member != nil {
			roles = member.Roles
		}
	}
	return RoleAllowed(allowed, roles)
}

func (b *Bot) rejectMedia(s *discordgo.Session, m mediaCommand, settings Settings, err error) {
	lang := m.language(settings)
	text := localizedError(lang, err)
	components := failurePanel(textDisplay(text), separator(), languageRow(registerMessageEmbed("error.friendly", nil, map[string]string{"header": text}), lang))
	if m.interaction != nil {
		_ = respondPanel(s, m.interaction, components...)
		return
	}
	// Keep the media channel clean: the rejected triggering message is removed
	// after the rejection panel is posted.
	if m.messageID != "" {
		_ = s.ChannelMessageDelete(m.channel, m.messageID)
	}
	_, _ = sendPanelReply(s, m.channel, m.reference, components...)
}

func (b *Bot) generateMedia(s *discordgo.Session, m mediaCommand, settings Settings) {
	lang := m.language(settings)
	if generations.userBusy(m.user) {
		b.rejectBusyMedia(s, m, settings)
		return
	}
	if m.kind == "" {
		if m.video {
			m.kind = "video"
		} else {
			m.kind = "image"
		}
	}
	// Role whitelist for the feature (guild channels).
	if m.guildID() != "" && !b.roleAllowedFor(s, m.guildID(), m.user, m.kind, settings) {
		b.rejectMedia(s, m, settings, newBotError("role.denied"))
		return
	}
	if err := m.validateContext(settings); err != nil {
		b.rejectMedia(s, m, settings, err)
		return
	}
	// When linked accounts are required, ask for the link before queuing.
	if settings.OnlyLinkedAccounts {
		if _, err := model.DiscordLinkedRelayToken(m.user); err != nil {
			b.rejectLinkRequired(s, m, settings)
			return
		}
	}
	if !m.wizardConfirmed && m.needsWizard(settings) {
		b.openMediaWizard(s, m, settings)
		return
	}
	if err := m.validate(settings); err != nil {
		b.rejectMedia(s, m, settings, err)
		return
	}
	// Serialize generations per billing account: the next request waits for the
	// previous one instead of running concurrently.
	relay, err := b.relayFor(m.user, settings)
	if err != nil {
		b.rejectMedia(s, m, settings, err)
		return
	}
	m.relay = relay
	accountKey := fmt.Sprintf("user:%d", relay.billingUserID)
	waited, release, ok := generations.acquire(b.ctx, accountKey, m.user, m.channel)
	if !ok {
		if b.ctx.Err() == nil {
			b.rejectBusyMedia(s, m, settings)
		}
		return
	}
	defer release()
	if waited {
		waitText := botText(lang, "generation.waiting")
		if m.interaction != nil {
			_ = respondPanel(s, m.interaction, textDisplay(waitText))
		} else {
			_, _ = sendPanel(s, m.channel, textDisplay(waitText))
		}
	}
	select {
	case mediaSlots <- struct{}{}:
		defer func() { <-mediaSlots }()
	default:
		b.rejectMedia(s, m, settings, newBotError("error.friendly"))
		return
	}
	m.media = &model.DiscordMedia{Kind: m.kind, DiscordUserID: m.user, DiscordUsername: m.username,
		SiteUserID: relay.accountID, BillingUserID: relay.billingUserID, TokenID: relay.tokenID,
		GuildID: m.guildID(), ChannelID: m.channel, Prompt: m.prompt, Model: m.modelName(settings)}
	claim, err := model.CreateDiscordMedia(m.media)
	if err != nil {
		log.Printf("Discord media provenance unavailable: %v", err)
		b.rejectMedia(s, m, settings, newBotError("error.friendly"))
		return
	}
	relay.mediaClaim = claim
	defer func() {
		if err := model.FinishDiscordMedia(m.media.ID); err != nil {
			log.Printf("Discord media completion recording failed: %v", err)
		}
	}()
	if m.video {
		b.generateVideoPanel(s, m, settings)
		return
	}
	var progress *discordgo.Message
	if m.interaction != nil {
		err := s.InteractionRespond(m.interaction.Interaction, &discordgo.InteractionResponse{Type: discordgo.InteractionResponseDeferredChannelMessageWithSource})
		if err != nil {
			return
		}
	} else {
		var err error
		progress, err = sendPanelReply(s, m.channel, m.reference, textDisplay(botText(lang, "media.processing")))
		if err != nil {
			return
		}
	}
	keepProgress := false
	if progress != nil {
		defer func() {
			if !keepProgress {
				_ = s.ChannelMessageDelete(m.channel, progress.ID)
			}
		}()
	}
	keepInteraction := false
	if m.interaction != nil {
		defer func() {
			if !keepInteraction {
				_ = s.InteractionResponseDelete(m.interaction.Interaction)
			}
		}()
	}
	output, err := b.runMedia(m, settings)
	if b.ctx.Err() != nil {
		return
	}
	var files []*discordgo.File
	kind := "image_failed"
	if err == nil && output != nil {
		files = []*discordgo.File{output.discordFile()}
		kind = "image_ready"
	} else {
		log.Printf("Discord image generation failed: %v", err)
	}
	data := map[string]string{
		"owner":  m.user,
		"prompt": m.prompt,
		"model":  m.modelName(settings),
		"error":  mediaFailureKey(err),
	}
	if m.media.SiteUserID == 0 {
		data["anonymous"] = "1"
	}
	if kind == "image_ready" {
		data["image"] = "attachment://" + output.name
	}
	if output != nil && output.size() > 0 {
		data["size"] = fmt.Sprintf("%.2f MiB", float64(output.size())/(1024*1024))
	}
	key := registerEmbed(kind, data)
	panel := renderEmbed(key, embedDescriptor{Kind: kind, Data: data}, lang)
	components := []discordgo.MessageComponent{container(panel...)}
	mentions := &discordgo.MessageAllowedMentions{Parse: []discordgo.AllowedMentionType{}}
	if kind == "image_failed" {
		if progress != nil && editPanelMessage(s, m.channel, progress.ID, panel...) == nil {
			keepProgress = true
			return
		}
		if m.interaction != nil {
			// The deferred interaction is a legacy message; the SDK cannot set
			// Components V2 flags on webhook edits, so retain its embed format.
			embed, rows := extractV1(panel)
			if _, editErr := s.InteractionResponseEdit(m.interaction.Interaction, &discordgo.WebhookEdit{
				Embeds: &[]*discordgo.MessageEmbed{embed}, Components: &rows, AllowedMentions: mentions,
			}); editErr == nil {
				keepInteraction = true
				return
			}
			_, _ = s.FollowupMessageCreate(m.interaction.Interaction, true, &discordgo.WebhookParams{
				Components: components, Flags: discordgo.MessageFlagsIsComponentsV2, AllowedMentions: mentions,
			})
		} else {
			_, _ = sendPanelReply(s, m.channel, m.reference, panel...)
		}
		return
	}
	if m.interaction != nil {
		_, err = s.FollowupMessageCreate(m.interaction.Interaction, true, &discordgo.WebhookParams{
			Components: components, Flags: discordgo.MessageFlagsIsComponentsV2, Files: files, AllowedMentions: mentions,
		})
	} else {
		_, err = s.ChannelMessageSendComplex(m.channel, &discordgo.MessageSend{
			Components: components, Flags: discordgo.MessageFlagsIsComponentsV2, Files: files, Reference: m.reference, AllowedMentions: mentions,
		})
	}
	if err != nil && len(files) > 0 && !discordPause.deadline().After(time.Now()) {
		// Some guild/client combinations reject Components V2 galleries. Keep
		// the generated image visible in the standard attachment embed too.
		embed, rows := extractV1(panel)
		files = []*discordgo.File{output.discordFile()}
		if m.interaction != nil {
			_, err = s.FollowupMessageCreate(m.interaction.Interaction, true, &discordgo.WebhookParams{Embeds: []*discordgo.MessageEmbed{embed}, Components: rows, Files: files, AllowedMentions: mentions})
		} else {
			_, err = s.ChannelMessageSendComplex(m.channel, &discordgo.MessageSend{Embeds: []*discordgo.MessageEmbed{embed}, Components: rows, Files: files, Reference: m.reference, AllowedMentions: mentions})
		}
	}
	if err != nil && !discordPause.deadline().After(time.Now()) {
		sendBotText(s, m.channel, botText(lang, "error.friendly"))
	}
}

func (b *Bot) rejectLinkRequired(s *discordgo.Session, m mediaCommand, settings Settings) {
	lang := m.language(settings)
	key := registerMessageEmbed("link.required", nil, nil)
	components := renderEmbed(key, embedDescriptor{Kind: "msg", Data: map[string]string{"msg": "link.required"}}, lang)
	if m.interaction != nil {
		_ = respondPanel(s, m.interaction, components...)
	} else {
		if m.messageID != "" {
			_ = s.ChannelMessageDelete(m.channel, m.messageID)
		}
		_, _ = sendPanelReply(s, m.channel, m.reference, components...)
	}
}

// generateVideoPanel posts a public generating panel, then edits the same
// panel on completion. When the video fits Discord's upload limit the file is
// attached to that same edited message together with the result embed.
func (b *Bot) generateVideoPanel(s *discordgo.Session, m mediaCommand, settings Settings) {
	lang := m.language(settings)
	modelName := m.modelName(settings)
	genData := map[string]string{
		"owner":   m.user,
		"prompt":  m.prompt,
		"model":   modelName,
		"quality": m.resolved.quality,
		"ratio":   m.resolved.ratio,
	}
	if m.media.SiteUserID == 0 {
		genData["anonymous"] = "1"
	}
	if m.resolved.duration > 0 {
		genData["duration"] = fmt.Sprintf("%d", m.resolved.duration)
	}
	genKey := registerEmbed("video_generating", genData)
	generating := renderEmbed(genKey, embedDescriptor{Kind: "video_generating", Data: genData}, lang)
	var panel *discordgo.Message
	var err error
	if m.interaction != nil {
		// Acknowledge the slash command immediately; the public panel is a
		// regular channel message so it stays editable/deletable after the
		// interaction token expires.
		_ = respondPanel(s, m.interaction, textDisplay(botText(lang, "video.generating_title")))
		defer func() { _ = s.InteractionResponseDelete(m.interaction.Interaction) }()
		panel, err = sendPanelReply(s, m.channel, nil, generating...)
	} else {
		panel, err = sendPanelReply(s, m.channel, m.reference, generating...)
	}
	if err != nil || panel == nil {
		return
	}
	if err := model.BindDiscordMediaMessages(m.media.ID, m.channel, panel.ID, ""); err != nil {
		log.Printf("Discord media panel binding failed: %v", err)
		return
	}
	output, runErr := b.runMedia(m, settings)
	if b.ctx.Err() != nil {
		return
	}
	if runErr != nil || output == nil {
		log.Printf("Discord video generation failed: %v", runErr)
		failData := map[string]string{"owner": m.user, "prompt": m.prompt, "model": modelName, "error": mediaFailureKey(runErr)}
		failKey := registerEmbed("video_failed", failData)
		components := renderEmbed(failKey, embedDescriptor{Kind: "video_failed", Data: failData}, lang)
		if err := editPanelMessage(s, panel.ChannelID, panel.ID, components...); err != nil {
			_, _ = sendPanelReply(s, m.channel, m.reference, components...)
			_ = s.ChannelMessageDelete(panel.ChannelID, panel.ID)
		}
		return
	}
	itemID := ""
	if output.taskID != "" {
		itemID = model.DiscordStudioVideoItemID(output.taskID)
	}
	linkLabel := "video"
	linkURL := ""
	if output.publicURL != "" {
		base := strings.TrimRight(strings.TrimSpace(system_setting.ServerAddress), "/")
		if strings.HasPrefix(output.publicURL, "http://") || strings.HasPrefix(output.publicURL, "https://") {
			linkURL = output.publicURL
		} else {
			linkURL = base + output.publicURL
		}
	}
	if linkURL == "" {
		base := strings.TrimRight(strings.TrimSpace(system_setting.ServerAddress), "/")
		if base != "" {
			linkURL = base + "/studio"
			linkLabel = "studio"
		}
	}
	readyData := map[string]string{
		"owner":     m.user,
		"prompt":    m.prompt,
		"model":     modelName,
		"quality":   m.resolved.quality,
		"ratio":     m.resolved.ratio,
		"size":      fmt.Sprintf("%.2f MiB", float64(output.size())/(1024*1024)),
		"item":      m.media.ID,
		"link":      linkURL,
		"link_kind": linkLabel,
	}
	if m.media.SiteUserID == 0 {
		readyData["anonymous"] = "1"
	}
	if m.resolved.duration > 0 {
		readyData["duration"] = fmt.Sprintf("%d", m.resolved.duration)
	}
	if output.size() > discordVideoUploadLimitBytes {
		readyData["toolarge"] = "1"
	}
	readyKey := registerEmbed("video_ready", readyData)
	components := renderEmbed(readyKey, embedDescriptor{Kind: "video_ready", Data: readyData}, lang)

	fileMessageID := ""
	componentsV2 := []discordgo.MessageComponent{container(components...)}
	editErr := error(nil)
	if output.size() > 0 && output.size() <= discordVideoUploadLimitBytes {
		_, editErr = s.ChannelMessageEditComplex(&discordgo.MessageEdit{
			ID:          panel.ID,
			Channel:     panel.ChannelID,
			Components:  &componentsV2,
			Flags:       discordgo.MessageFlagsIsComponentsV2,
			Files:       []*discordgo.File{output.discordFile()},
			Attachments: &[]*discordgo.MessageAttachment{},
		})
	}
	if output.size() == 0 || output.size() > discordVideoUploadLimitBytes || editErr != nil {
		if editErr != nil {
			log.Printf("Discord video file edit failed, retrying without attachment: %v", editErr)
		}
		_ = editPanelMessage(s, panel.ChannelID, panel.ID, components...)
		if output.size() > 0 && output.size() <= discordVideoUploadLimitBytes && editErr != nil {
			// Last resort: deliver the file separately (the embed stays on the panel).
			fileMsg, sendErr := s.ChannelMessageSendComplex(panel.ChannelID, &discordgo.MessageSend{
				Content: fmt.Sprintf("Video for <@%s>", m.user),
				Files:   []*discordgo.File{output.discordFile()},
				Reference: &discordgo.MessageReference{
					MessageID: panel.ID,
					ChannelID: panel.ChannelID,
					GuildID:   m.guildID(),
				},
				AllowedMentions: &discordgo.MessageAllowedMentions{Parse: []discordgo.AllowedMentionType{}, RepliedUser: true},
			})
			if sendErr == nil && fileMsg != nil {
				fileMessageID = fileMsg.ID
			}
		}
	}
	if output.accountID > 0 {
		model.SetDiscordStudioVideoMessages(output.accountID, itemID, panel.ChannelID, panel.ID, fileMessageID)
	} else if user, userErr := findUserByDiscordID(m.user); userErr == nil && user != nil {
		model.SetDiscordStudioVideoMessages(user.Id, itemID, panel.ChannelID, panel.ID, fileMessageID)
	}
	if err := model.BindDiscordMediaMessages(m.media.ID, m.channel, panel.ID, fileMessageID); err != nil {
		log.Printf("Discord media file message binding failed: %v", err)
	}
}

func editPanelMessage(s *discordgo.Session, channelID, messageID string, components ...discordgo.MessageComponent) error {
	if channelID == "" || messageID == "" {
		return errors.New("missing message")
	}
	rows := []discordgo.MessageComponent{container(components...)}
	_, err := s.ChannelMessageEditComplex(&discordgo.MessageEdit{
		ID:         messageID,
		Channel:    channelID,
		Components: &rows,
		Flags:      discordgo.MessageFlagsIsComponentsV2,
	})
	if err == nil {
		return nil
	}
	embed, fallbackRows := extractV1(components)
	_, err = s.ChannelMessageEditComplex(&discordgo.MessageEdit{
		ID:         messageID,
		Channel:    channelID,
		Embeds:     &[]*discordgo.MessageEmbed{embed},
		Components: &fallbackRows,
	})
	return err
}

func (b *Bot) runMedia(m mediaCommand, settings Settings) (*mediaOutput, error) {
	relay := m.relay
	if relay == nil || m.media == nil {
		return nil, model.ErrDiscordMediaUnavailable
	}
	resolved, err := m.resolve(settings)
	if err != nil {
		return nil, err
	}
	m.resolved = resolved
	ctx, cancel := context.WithTimeout(b.ctx, 12*time.Minute)
	defer cancel()
	relay.ctx = ctx

	referenceLimit := func(ref mediaRef) int64 {
		if resolved.model != nil {
			if limit, limitErr := service.StudioReferenceLimitBytes(resolved.model.ReferenceFileLimits, ref.Format); limitErr == nil {
				return limit
			}
		}
		return 8 << 20
	}
	encode := func(ref mediaRef) (string, error) {
		data, err := b.downloadReference(ctx, ref.URL, ref.Format, referenceLimit(ref))
		if err != nil {
			return "", err
		}
		info := service.StudioReferenceFormats[strings.ToLower(ref.Format)]
		mime := info.MIME
		if mime == "" {
			mime = http.DetectContentType(data)
		}
		return "data:" + mime + ";base64," + base64.StdEncoding.EncodeToString(data), nil
	}

	startFrame := ""
	if m.startRef != nil {
		startFrame, err = encode(*m.startRef)
		if err != nil {
			return nil, err
		}
	}
	endFrame := ""
	if m.endRef != nil {
		endFrame, err = encode(*m.endRef)
		if err != nil {
			return nil, err
		}
	}
	var images, audios, videos []string
	for _, ref := range m.refs {
		encoded, err := encode(ref)
		if err != nil {
			return nil, err
		}
		switch ref.Kind {
		case "audio":
			audios = append(audios, encoded)
		case "video":
			videos = append(videos, encoded)
		default:
			images = append(images, encoded)
		}
	}
	if err := m.validate(currentSettings()); err != nil {
		return nil, err
	}
	if m.video {
		combined := append(append(append([]string{}, images...), audios...), videos...)
		counts := service.StudioReferenceCounts{Images: len(images), Audio: len(audios), Video: len(videos)}
		payload := buildVideoPayload(m.modelName(settings), m.prompt, startFrame, endFrame, combined, counts, resolved)
		return relay.video(payload, m.prompt, m.modelName(settings), resolved)
	}
	payload := map[string]any{"model": m.modelName(settings), "prompt": m.prompt, "n": 1}
	if len(images) > 0 {
		payload["images"] = images
	}
	if resolved.quality != "" {
		payload["quality"] = resolved.quality
	}
	if resolved.size != "" {
		payload["size"] = resolved.size
	}
	if resolved.ratio != "" {
		payload["ratio"] = resolved.ratio
	}
	var response struct {
		Data  []dto.ImageData       `json:"data"`
		Error *dto.OpenAIVideoError `json:"error"`
	}
	if _, _, err = relay.request("/v1/images/generations", payload, &response); err != nil {
		return nil, err
	}
	if response.Error != nil || len(response.Data) == 0 {
		return nil, errors.New("The relay returned no image.")
	}
	item := response.Data[0]
	encoded := item.B64Json
	if encoded == "" && strings.HasPrefix(item.Url, "data:image/") {
		_, encoded, _ = strings.Cut(item.Url, ",")
	}
	var data []byte
	if encoded != "" {
		data, err = base64.StdEncoding.DecodeString(encoded)
		if err != nil {
			return nil, errors.New("Invalid image data.")
		}
	} else {
		data, err = b.downloadImage(ctx, item.Url, localRelayMaxMediaBody)
		if err != nil {
			return nil, err
		}
	}
	mime := http.DetectContentType(data)
	ext, ok := imageExtensions[mime]
	if !ok {
		return nil, errors.New("Unsupported image response.")
	}
	if m.media.SiteUserID == 0 {
		if err := service.StoreDiscordImage(m.media, data, ext); err != nil {
			return nil, err
		}
	}
	return &mediaOutput{data: data, name: "image" + ext, contentType: mime}, nil
}

var imageExtensions = map[string]string{"image/jpeg": ".jpg", "image/png": ".png", "image/webp": ".webp", "image/gif": ".gif"}

func (b *Bot) downloadImage(ctx context.Context, raw string, limit int) ([]byte, error) {
	if raw == "" || limit < 1 {
		return nil, errors.New("Missing or oversized image.")
	}
	res, err := b.fetchImage(ctx, raw)
	if err != nil {
		return nil, errors.New("Image download unavailable.")
	}
	defer res.Body.Close()
	if res.StatusCode == 429 {
		return nil, fmt.Errorf("Image download rate limited (429); retry after %d s", int64(time.Until(service.FetchRetryDeadline(res.Header.Get("Retry-After"), time.Now()))/time.Second)+1)
	}
	if res.StatusCode != 200 || res.ContentLength > int64(limit) {
		return nil, errors.New("Image unavailable or too large.")
	}
	data, err := io.ReadAll(io.LimitReader(res.Body, int64(limit)+1))
	if _, ok := imageExtensions[http.DetectContentType(data)]; err != nil || len(data) > limit || !ok {
		return nil, errors.New("Invalid or oversized image.")
	}
	return data, nil
}

// downloadReference fetches one Studio reference of the given format, enforcing
// the model's byte limit and verifying the real content matches the extension.
func (b *Bot) downloadReference(ctx context.Context, raw, format string, limit int64) ([]byte, error) {
	if raw == "" || limit < 1 {
		return nil, errors.New("Missing or oversized reference.")
	}
	res, err := b.fetchImage(ctx, raw)
	if err != nil {
		return nil, errors.New("Reference download unavailable.")
	}
	defer res.Body.Close()
	if res.StatusCode == 429 {
		return nil, fmt.Errorf("Reference download rate limited (429); retry after %d s", int64(time.Until(service.FetchRetryDeadline(res.Header.Get("Retry-After"), time.Now()))/time.Second)+1)
	}
	if res.StatusCode != 200 || (res.ContentLength > 0 && res.ContentLength > limit) {
		return nil, errors.New("Reference unavailable or too large.")
	}
	data, err := io.ReadAll(io.LimitReader(res.Body, limit+1))
	if err != nil || len(data) == 0 || int64(len(data)) > limit || !service.StudioReferenceContentMatches(format, data) {
		return nil, errors.New("Invalid or oversized reference.")
	}
	return data, nil
}

func videoReferenceImageURLs(attachments []*discordgo.MessageAttachment) []string {
	var urls []string
	for _, a := range attachments {
		if a == nil || a.URL == "" || a.Size < 0 || a.Size > 8<<20 {
			continue
		}
		contentType, _, _ := strings.Cut(strings.ToLower(a.ContentType), ";")
		if contentType == "" {
			switch strings.ToLower(path.Ext(a.Filename)) {
			case ".png", ".jpg", ".jpeg", ".webp", ".gif":
			default:
				continue
			}
		} else if _, ok := imageExtensions[contentType]; !ok {
			continue
		}
		urls = append(urls, a.URL)
	}
	return urls
}

// attachmentFormat derives the lowercase Studio format name of a Discord
// attachment from its content type or filename extension.
func attachmentFormat(a *discordgo.MessageAttachment) string {
	if a == nil {
		return ""
	}
	contentType, _, _ := strings.Cut(strings.ToLower(a.ContentType), ";")
	switch contentType {
	case "image/png":
		return "png"
	case "image/jpeg", "image/jpg":
		return "jpg"
	case "image/webp":
		return "webp"
	case "image/gif":
		return "gif"
	case "video/mp4":
		return "mp4"
	case "video/webm":
		return "webm"
	case "video/quicktime":
		return "mov"
	case "audio/mpeg", "audio/mp3":
		return "mp3"
	case "audio/wav", "audio/x-wav", "audio/wave":
		return "wav"
	case "audio/ogg":
		return "ogg"
	case "audio/mp4", "audio/x-m4a", "audio/m4a":
		return "m4a"
	}
	ext := strings.TrimPrefix(strings.ToLower(path.Ext(a.Filename)), ".")
	if _, ok := service.StudioReferenceFormats[ext]; ok {
		return ext
	}
	return ""
}

// mediaRefFromAttachment validates one Discord attachment against the selected
// model's reference rules (format allowlist and MiB limit). With no configured
// model only images within the legacy 8 MiB bound are accepted.
func mediaRefFromAttachment(a *discordgo.MessageAttachment, model *operation_setting.MediaModel) (mediaRef, bool) {
	if a == nil || strings.TrimSpace(a.URL) == "" {
		return mediaRef{}, false
	}
	format := attachmentFormat(a)
	info, ok := service.StudioReferenceFormats[format]
	if !ok {
		return mediaRef{}, false
	}
	if model == nil {
		if info.Kind != "image" || a.Size < 0 || a.Size > 8<<20 {
			return mediaRef{}, false
		}
	} else {
		if !model.ReferenceFileLimits.AllowsFormat(format) {
			return mediaRef{}, false
		}
		limit, err := service.StudioReferenceLimitBytes(model.ReferenceFileLimits, format)
		if err != nil {
			return mediaRef{}, false
		}
		if a.Size < 0 || (a.Size > 0 && int64(a.Size) > limit) {
			return mediaRef{}, false
		}
	}
	return mediaRef{URL: a.URL, Format: format, Kind: info.Kind, Name: a.Filename}, true
}

// classifyAttachments turns Discord message attachments into start/end frames
// and references. When hasStart/hasEnd are set, the first matching image
// attachments become the frames; everything else is a reference.
func classifyAttachments(attachments []*discordgo.MessageAttachment, model *operation_setting.MediaModel, hasStart, hasEnd bool) (startRef, endRef *mediaRef, refs []mediaRef, invalid bool) {
	for _, attachment := range attachments {
		if attachment == nil {
			continue
		}
		ref, ok := mediaRefFromAttachment(attachment, model)
		if !ok {
			invalid = true
			continue
		}
		if ref.Kind == "image" && hasStart && startRef == nil {
			copied := ref
			startRef = &copied
			continue
		}
		if ref.Kind == "image" && hasEnd && endRef == nil {
			copied := ref
			endRef = &copied
			continue
		}
		refs = append(refs, ref)
	}
	return startRef, endRef, refs, invalid
}

// refFromInteractionAttachment resolves one attachment option to a mediaRef.
func refFromInteractionAttachment(data discordgo.ApplicationCommandInteractionData, optionName string, model *operation_setting.MediaModel) (mediaRef, bool, bool) {
	option := data.GetOption(optionName)
	if option == nil {
		return mediaRef{}, false, false
	}
	id, ok := option.Value.(string)
	if !ok || option.Type != discordgo.ApplicationCommandOptionAttachment || data.Resolved == nil {
		return mediaRef{}, true, true
	}
	attachment := data.Resolved.Attachments[id]
	ref, valid := mediaRefFromAttachment(attachment, model)
	if !valid {
		return mediaRef{}, true, true
	}
	return ref, true, false
}

func buildVideoRequest(modelName, prompt, startFrame string, references []string) map[string]any {
	request := map[string]any{"model": modelName, "prompt": prompt}
	if startFrame != "" {
		request["start_frame"] = startFrame
		request["image_url"] = startFrame
	}
	if len(references) > 0 {
		request["reference_images"] = references
	}
	return request
}

// buildVideoPayload builds the /v1/videos submission body including every
// supported Studio option when the model is configured in the catalog.
func buildVideoPayload(modelName, prompt, startFrame, endFrame string, references []string, counts service.StudioReferenceCounts, resolved resolvedMedia) map[string]any {
	request := buildVideoRequest(modelName, prompt, startFrame, references)
	if endFrame != "" {
		request["end_frame"] = endFrame
	}
	if resolved.durationSet && resolved.duration > 0 {
		request["duration"] = resolved.duration
	}
	if resolved.quality != "" {
		request["quality"] = resolved.quality
	}
	if resolved.ratio != "" {
		request["ratio"] = resolved.ratio
	}
	if counts.Audio > 0 || counts.Video > 0 {
		request["metadata"] = map[string]any{
			"reference_images":      references,
			"reference_image_count": counts.Images,
			"reference_audio_count": counts.Audio,
			"reference_video_count": counts.Video,
		}
	}
	return request
}

func (l *localRelay) video(payload map[string]any, prompt, modelName string, resolved resolvedMedia) (*mediaOutput, error) {
	const videos = "/v1/videos"
	var task dto.OpenAIVideo
	if _, _, err := l.request(videos, payload, &task); err != nil {
		return nil, err
	}
	id := task.ID
	if id == "" {
		id = task.TaskID
	}
	if task.Error != nil || !publicTaskID.MatchString(id) || (task.TaskID != "" && task.TaskID != id) {
		return nil, errors.New("Video submission failed.")
	}
	if l.accountID > 0 {
		model.EnsureDiscordStudioVideo(l.accountID, id, prompt, modelName, time.Now().Unix())
	}
	endpoint := videos + "/" + id
	for poll := 0; poll < 120; poll++ {
		if poll > 0 {
			select {
			case <-l.ctx.Done():
				return nil, newBotError("error.video_pending")
			case <-time.After(5 * time.Second):
			}
		}
		var status dto.OpenAIVideo
		if _, _, err := l.request(endpoint, nil, &status); err != nil {
			return nil, err
		}
		if status.Error != nil || status.ID != id {
			return nil, errors.New("Video status unavailable.")
		}
		switch strings.ToLower(status.Status) {
		case "completed", "succeeded", "success":
			data, _, err := l.request(endpoint+"/content", nil, nil)
			if err != nil {
				return nil, err
			}
			ext := "mp4"
			if !service.StudioReferenceContentMatches(ext, data) {
				ext = "webm"
				if !service.StudioReferenceContentMatches(ext, data) {
					return nil, errors.New("Unsupported video response.")
				}
			}
			publicURL := ""
			if l.accountID > 0 {
				publicURL = model.DiscordVideoPublicURL(l.accountID, id)
			}
			return &mediaOutput{
				data:        data,
				name:        "video." + ext,
				contentType: "video/" + ext,
				publicURL:   publicURL,
				taskID:      id,
				accountID:   l.accountID,
			}, nil
		case "queued", "pending", "submitted", "in_progress", "processing", "running":
		default:
			return nil, newBotError("error.video_failed")
		}
	}
	return nil, newBotError("error.video_pending")
}

// handleVideoComponent handles the creator-only Delete and Send to DM buttons
// attached to a completed Discord video panel.
func (b *Bot) handleVideoComponent(s *discordgo.Session, i *discordgo.InteractionCreate, customID string) {
	lang := NormalizeBotLanguage(currentSettings().Language)
	respondError := func(text string) {
		_ = s.InteractionRespond(i.Interaction, &discordgo.InteractionResponse{
			Type: discordgo.InteractionResponseChannelMessageWithSource,
			Data: &discordgo.InteractionResponseData{Content: text, Flags: discordgo.MessageFlagsEphemeral},
		})
	}
	parts := strings.SplitN(customID, ":", 4)
	if len(parts) != 4 || interactionUserID(i) == "" {
		respondError(botText(lang, "error.friendly"))
		return
	}
	action, creatorID, mediaID := parts[1], parts[2], parts[3]
	if interactionUserID(i) != creatorID {
		respondError(botText(lang, "owner.only"))
		return
	}
	messageID := ""
	if i.Message != nil {
		messageID = i.Message.ID
	}
	media, err := model.GetDiscordMediaComponent(mediaID, interactionUserID(i), i.GuildID, i.ChannelID, messageID)
	if err != nil || media.Kind != "video" {
		respondError(botText(lang, "owner.only"))
		return
	}
	if action == "del" {
		_ = s.InteractionRespond(i.Interaction, &discordgo.InteractionResponse{Type: discordgo.InteractionResponseDeferredMessageUpdate})
		for _, id := range []string{media.MessageID, media.FileMessageID} {
			if id != "" {
				if err := s.ChannelMessageDelete(media.ChannelID, id); err != nil {
					log.Printf("Discord video message deletion failed: %v", err)
				}
			}
		}
		return
	}
	if action != "dm" {
		respondError(botText(lang, "error.friendly"))
		return
	}
	_ = s.InteractionRespond(i.Interaction, &discordgo.InteractionResponse{
		Type: discordgo.InteractionResponseDeferredChannelMessageWithSource,
		Data: &discordgo.InteractionResponseData{Flags: discordgo.MessageFlagsEphemeral},
	})
	replyEphemeral := func(text string) {
		_, _ = s.FollowupMessageCreate(i.Interaction, true, &discordgo.WebhookParams{Content: text, Flags: discordgo.MessageFlagsEphemeral})
	}
	task, exists, taskErr := model.GetByTaskId(media.BillingUserID, media.TaskID)
	if taskErr != nil || !exists || task.PrivateData.DiscordMediaID != media.ID {
		replyEphemeral(botText(lang, "video.no_longer"))
		return
	}
	file, fileErr := service.OpenTaskVideo(task)
	if fileErr != nil {
		replyEphemeral(botText(lang, "video.no_longer"))
		return
	}
	defer file.Close()
	dm, dmErr := s.UserChannelCreate(creatorID)
	if dmErr != nil || dm == nil {
		replyEphemeral(botText(lang, "video.dm_unavailable"))
		return
	}
	info, statErr := file.Stat()
	if statErr == nil && info.Size() > 0 && info.Size() <= discordVideoUploadLimitBytes {
		_, sendErr := s.ChannelMessageSendComplex(dm.ID, &discordgo.MessageSend{
			Content:         truncateText(media.Prompt, 1500),
			Files:           []*discordgo.File{{Name: "video" + filepath.Ext(file.Name()), ContentType: "video/mp4", Reader: file}},
			AllowedMentions: &discordgo.MessageAllowedMentions{Parse: []discordgo.AllowedMentionType{}},
		})
		if sendErr == nil {
			replyEphemeral(botText(lang, "video.dm_sent"))
			return
		}
	}
	// Never publish the shared billing account's authenticated task URL as a
	// link. A failed/oversized attachment stays private and is reported honestly.
	replyEphemeral(botText(lang, "video.dm_unavailable"))
}

func readDiscordVideoBytes(publicURL string, limit int64) ([]byte, string, string) {
	if limit <= 0 || !strings.HasPrefix(publicURL, "/uploads/videos/") {
		return nil, "", ""
	}
	rel := strings.TrimPrefix(publicURL, "/")
	clean := filepath.ToSlash(filepath.Clean(rel))
	if !strings.HasPrefix(clean, "uploads/videos/") || strings.Contains(clean, "..") {
		return nil, "", ""
	}
	info, err := os.Stat(clean)
	if err != nil || info.IsDir() || info.Size() <= 0 || info.Size() > limit {
		return nil, "", ""
	}
	data, err := os.ReadFile(clean)
	if err != nil {
		return nil, "", ""
	}
	ext := strings.ToLower(filepath.Ext(clean))
	if ext == "" {
		ext = ".mp4"
	}
	contentType := "video/mp4"
	if ext == ".webm" {
		contentType = "video/webm"
	}
	return data, "video" + ext, contentType
}

func mediaFailureText(lang string, data map[string]string) string {
	if suffix, ok := strings.CutPrefix(data["error"], "error.relay_status:"); ok {
		if status, err := strconv.Atoi(suffix); err == nil && status >= 100 && status <= 599 {
			return botText(lang, "error.relay_status", status)
		}
	}
	if key := data["error"]; key != "" && botCatalog[key] != nil {
		return botText(lang, key)
	}
	return botText(lang, "error.friendly")
}

func mediaFailureKey(err error) string {
	var known *botError
	if errors.As(err, &known) {
		if known.Key == "error.relay_status" && len(known.Args) == 1 {
			return fmt.Sprintf("error.relay_status:%v", known.Args[0])
		}
		if botCatalog[known.Key] != nil && len(known.Args) == 0 {
			return known.Key
		}
	}
	return "error.friendly"
}
