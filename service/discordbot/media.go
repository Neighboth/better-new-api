package discordbot

import (
	"bytes"
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/relaykit/dto"
	"github.com/QuantumNous/new-api/service"
	"github.com/QuantumNous/new-api/setting/system_setting"
	"github.com/bwmarrin/discordgo"
)

// Hold a slot through download, submission, polling and delivery. discordgo
// dispatches handlers asynchronously; no extra queued goroutine is needed.
var mediaSlots = make(chan struct{}, 4)
var publicTaskID = regexp.MustCompile(`^task_[a-zA-Z0-9_-]{1,128}$`)

// discordVideoUploadLimitBytes is the conservative Discord upload limit for
// messages (non-boosted servers). Larger files are linked instead of attached.
const discordVideoUploadLimitBytes = 8 << 20

type mediaCommand struct {
	channel, user, prompt string
	video, start, invalid bool
	images                []string
	interaction           *discordgo.InteractionCreate
	reference             *discordgo.MessageReference
}

type mediaOutput struct {
	data        []byte
	name        string
	contentType string
	publicURL   string
	taskID      string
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

func (m mediaCommand) validate(settings Settings) error {
	switch {
	case !settings.Enabled || m.user == "":
		return errors.New("Discord generation unavailable.")
	case m.video && (settings.VideoChannelID == "" || settings.VideoChannelID != m.channel):
		return errors.New("Video commands are only enabled in the configured video channel.")
	case !m.video && (settings.ImageChannelID == "" || settings.ImageChannelID != m.channel):
		return errors.New("Image commands are only enabled in the configured image channel.")
	case m.video && !settings.VideoEnabled:
		return errors.New("Video generation is disabled by the administrator.")
	case m.video && settings.VideoModel == "":
		return errors.New("No Discord video model is configured.")
	case !m.video && settings.ImageModel == "":
		return errors.New("No Discord image model is configured.")
	case strings.TrimSpace(m.prompt) == "":
		return errors.New("A prompt is required.")
	case m.start && len(m.images) == 0:
		return errors.New("Attach an image to use as the video's starting frame.")
	case m.invalid || len(m.images) > 10:
		return errors.New("Attach only PNG, JPEG, GIF or WebP images (8 MiB total).")
	}
	for _, raw := range m.images {
		u, err := url.Parse(raw)
		if err != nil || u.Scheme != "https" || u.User != nil || (u.Host != "cdn.discordapp.com" && u.Host != "media.discordapp.net") || !strings.HasPrefix(u.Path, "/attachments/") {
			return errors.New("Use image attachments from Discord.")
		}
	}
	return nil
}

func (b *Bot) generateMedia(s *discordgo.Session, m mediaCommand, settings Settings) {
	err := m.validate(settings)
	if err == nil {
		select {
		case mediaSlots <- struct{}{}:
			defer func() { <-mediaSlots }()
		default:
			err = errors.New("Media generation is busy. Please try later.")
		}
	}
	if err != nil {
		if m.interaction != nil {
			_ = respondPanel(s, m.interaction, textDisplay(err.Error()))
		} else {
			sendBotText(s, m.channel, err.Error())
		}
		return
	}
	if m.video {
		b.generateVideoPanel(s, m, settings)
		return
	}
	if m.interaction != nil {
		err = s.InteractionRespond(m.interaction.Interaction, &discordgo.InteractionResponse{Type: discordgo.InteractionResponseDeferredChannelMessageWithSource})
	} else {
		_, err = sendPanelReply(s, m.channel, m.reference, textDisplay("Processing your request..."))
	}
	if err != nil {
		return
	}
	output, err := b.runMedia(m, settings)
	if b.ctx.Err() != nil {
		return
	}
	var files []*discordgo.File
	content := "Image ready."
	if err != nil {
		content = err.Error()
	} else {
		files = []*discordgo.File{output.discordFile()}
	}
	mentions := &discordgo.MessageAllowedMentions{Parse: []discordgo.AllowedMentionType{}}
	if m.interaction != nil {
		_, err = s.FollowupMessageCreate(m.interaction.Interaction, true, &discordgo.WebhookParams{Content: content, Files: files, AllowedMentions: mentions})
	} else {
		_, err = s.ChannelMessageSendComplex(m.channel, &discordgo.MessageSend{Content: content, Files: files, Reference: m.reference, AllowedMentions: mentions})
	}
	if err != nil && len(files) > 0 && !discordPause.deadline().After(time.Now()) {
		sendBotText(s, m.channel, "Media generated, but Discord could not confirm the upload.")
	}
}

// generateVideoPanel posts a public generating panel, then edits the same
// panel on completion with the result information and creator-only buttons.
func (b *Bot) generateVideoPanel(s *discordgo.Session, m mediaCommand, settings Settings) {
	generating := []discordgo.MessageComponent{
		textDisplay(fmt.Sprintf("<@%s> video generation started", m.user)),
		separator(),
		textDisplay(fmt.Sprintf("**Prompt:** %s\n**Model:** %s\n**Status:** generating...", m.prompt, settings.VideoModel)),
	}
	var panel *discordgo.Message
	var err error
	if m.interaction != nil {
		// Acknowledge the slash command immediately; the public panel is a
		// regular channel message so it stays editable/deletable after the
		// interaction token expires.
		_ = respondPanel(s, m.interaction, textDisplay("Video generation started. The result will be posted in this channel."))
		panel, err = sendPanelReply(s, m.channel, nil, generating...)
	} else {
		panel, err = sendPanelReply(s, m.channel, m.reference, generating...)
	}
	if err != nil || panel == nil {
		return
	}
	output, runErr := b.runMedia(m, settings)
	if b.ctx.Err() != nil {
		return
	}
	if runErr != nil || output == nil {
		message := "Video generation failed."
		if runErr != nil {
			message = runErr.Error()
		}
		_ = editPanelMessage(s, panel.ChannelID, panel.ID,
			textDisplay(fmt.Sprintf("<@%s> video generation failed", m.user)),
			separator(),
			textDisplay(message),
		)
		return
	}
	itemID := ""
	if output.taskID != "" {
		itemID = model.DiscordStudioVideoItemID(output.taskID)
	}
	components := b.completedVideoComponents(m, settings, output, itemID)
	_ = editPanelMessage(s, panel.ChannelID, panel.ID, components...)

	fileMessageID := ""
	if itemID == "" {
		return
	}
	if output.size() > 0 && output.size() <= discordVideoUploadLimitBytes {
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
	if user, userErr := findUserByDiscordID(m.user); userErr == nil && user != nil {
		model.SetDiscordStudioVideoMessages(user.Id, itemID, panel.ChannelID, panel.ID, fileMessageID)
	}
}

func mGuildIDOrEmpty(m *discordgo.MessageReference) string {
	if m == nil {
		return ""
	}
	return m.GuildID
}

func (m mediaCommand) guildID() string {
	return mGuildIDOrEmpty(m.reference)
}

func (b *Bot) completedVideoComponents(m mediaCommand, settings Settings, output *mediaOutput, itemID string) []discordgo.MessageComponent {
	linkLabel := "Open the video"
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
			linkLabel = "Open Studio"
		}
	}
	info := fmt.Sprintf("**Prompt:** %s\n**Model:** %s\n**Size:** %.2f MiB", m.prompt, settings.VideoModel, float64(output.size())/(1024*1024))
	if output.size() > discordVideoUploadLimitBytes {
		info += "\n**Note:** The video exceeds the Discord upload limit; use the link to watch it."
	}
	if linkURL != "" {
		info += fmt.Sprintf("\n[%s](%s)", linkLabel, linkURL)
	}
	components := []discordgo.MessageComponent{
		textDisplay(fmt.Sprintf("<@%s> video ready", m.user)),
		separator(),
		textDisplay(info),
	}
	if itemID != "" {
		components = append(components, actionRow(
			dangerButton(fmt.Sprintf("dv:del:%s:%s", m.user, itemID), "Delete"),
			secondaryButton(fmt.Sprintf("dv:dm:%s:%s", m.user, itemID), "Send to DM"),
		))
		components = append(components, textDisplay(fmt.Sprintf("_Only <@%s> can use these buttons._", m.user)))
	}
	return components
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
	relay, err := b.relayFor(m.user, settings)
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(b.ctx, 12*time.Minute)
	defer cancel()
	relay.ctx = ctx
	// Keep signed CDN URLs out of provider requests and enforce the aggregate
	// limit on bytes actually read, regardless of declared attachment size.
	remaining := 8 << 20
	var images []string
	for _, raw := range m.images {
		data, err := b.downloadImage(ctx, raw, remaining)
		if err != nil {
			return nil, err
		}
		remaining -= len(data)
		images = append(images, "data:"+http.DetectContentType(data)+";base64,"+base64.StdEncoding.EncodeToString(data))
	}
	if err := m.validate(currentSettings()); err != nil {
		return nil, err
	}
	if m.video {
		frame := ""
		if m.start {
			frame, images = images[0], images[1:]
		}
		return relay.video(buildVideoRequest(settings.VideoModel, m.prompt, frame, images), m.prompt, settings.VideoModel)
	}
	payload := map[string]any{"model": settings.ImageModel, "prompt": m.prompt, "n": 1}
	if len(images) > 0 {
		payload["images"] = images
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

func (l *localRelay) video(payload map[string]any, prompt, modelName string) (*mediaOutput, error) {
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
				return nil, errors.New("Video processing timed out.")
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
			}, nil
		case "queued", "pending", "submitted", "in_progress", "processing", "running":
		default:
			return nil, errors.New("Video generation failed.")
		}
	}
	return nil, errors.New("Video is still processing. Check the task before resubmitting.")
}

// handleVideoComponent handles the creator-only Delete and Send to DM buttons
// attached to a completed Discord video panel.
func (b *Bot) handleVideoComponent(s *discordgo.Session, i *discordgo.InteractionCreate, customID string) {
	parts := strings.SplitN(customID, ":", 4)
	if len(parts) != 4 || i.Message == nil || i.User == nil {
		return
	}
	action, creatorID, itemID := parts[1], parts[2], parts[3]
	if i.User.ID != creatorID {
		_ = s.InteractionRespond(i.Interaction, &discordgo.InteractionResponse{
			Type: discordgo.InteractionResponseChannelMessageWithSource,
			Data: &discordgo.InteractionResponseData{Content: "Only the user who created this video can use this button.", Flags: discordgo.MessageFlagsEphemeral},
		})
		return
	}
	user, err := findUserByDiscordID(creatorID)
	if err != nil || user == nil {
		_ = s.InteractionRespond(i.Interaction, &discordgo.InteractionResponse{
			Type: discordgo.InteractionResponseChannelMessageWithSource,
			Data: &discordgo.InteractionResponseData{Content: "The linked account could not be found.", Flags: discordgo.MessageFlagsEphemeral},
		})
		return
	}
	if action == "del" {
		_ = s.InteractionRespond(i.Interaction, &discordgo.InteractionResponse{Type: discordgo.InteractionResponseDeferredMessageUpdate})
		_ = s.ChannelMessageDelete(i.ChannelID, i.Message.ID)
		if item, itemErr := model.GetStudioItem(user.Id, itemID); itemErr == nil && item != nil {
			var payload struct {
				Discord struct {
					ChannelID     string `json:"channel_id"`
					MessageID     string `json:"message_id"`
					FileMessageID string `json:"file_message_id"`
				} `json:"discord"`
			}
			if common.UnmarshalJsonStr(item.Payload, &payload) == nil {
				channelID := payload.Discord.ChannelID
				if channelID == "" {
					channelID = i.ChannelID
				}
				if payload.Discord.FileMessageID != "" {
					_ = s.ChannelMessageDelete(channelID, payload.Discord.FileMessageID)
				}
				if payload.Discord.MessageID != "" && payload.Discord.MessageID != i.Message.ID {
					_ = s.ChannelMessageDelete(channelID, payload.Discord.MessageID)
				}
			}
		}
		return
	}
	if action != "dm" {
		return
	}
	_ = s.InteractionRespond(i.Interaction, &discordgo.InteractionResponse{
		Type: discordgo.InteractionResponseDeferredChannelMessageWithSource,
		Data: &discordgo.InteractionResponseData{Flags: discordgo.MessageFlagsEphemeral},
	})
	item, itemErr := model.GetStudioItem(user.Id, itemID)
	if itemErr != nil || item == nil {
		_, _ = s.FollowupMessageCreate(i.Interaction, true, &discordgo.WebhookParams{Content: "The generated video is no longer available.", Flags: discordgo.MessageFlagsEphemeral})
		return
	}
	var payload struct {
		TaskID   string                 `json:"taskId"`
		Prompt   string                 `json:"prompt"`
		URLs     []string               `json:"urls"`
		Settings map[string]interface{} `json:"settings"`
	}
	if commonErr := common.UnmarshalJsonStr(item.Payload, &payload); commonErr != nil {
		payload.URLs = nil
	}
	videoURL := ""
	if len(payload.URLs) > 0 {
		videoURL = strings.TrimSpace(payload.URLs[0])
	}
	if videoURL == "" && payload.TaskID != "" {
		videoURL = model.DiscordVideoPublicURL(user.Id, payload.TaskID)
	}
	if videoURL == "" {
		_, _ = s.FollowupMessageCreate(i.Interaction, true, &discordgo.WebhookParams{Content: "The generated video is no longer available.", Flags: discordgo.MessageFlagsEphemeral})
		return
	}
	dm, dmErr := s.UserChannelCreate(creatorID)
	if dmErr != nil || dm == nil {
		_, _ = s.FollowupMessageCreate(i.Interaction, true, &discordgo.WebhookParams{Content: "Could not open a direct message channel. Allow DMs from server members and try again.", Flags: discordgo.MessageFlagsEphemeral})
		return
	}
	base := strings.TrimRight(strings.TrimSpace(system_setting.ServerAddress), "/")
	absolute := videoURL
	if !strings.HasPrefix(videoURL, "http://") && !strings.HasPrefix(videoURL, "https://") {
		absolute = base + videoURL
	}
	data, name, contentType := readDiscordVideoBytes(videoURL, discordVideoUploadLimitBytes)
	if len(data) > 0 {
		_, sendErr := s.ChannelMessageSendComplex(dm.ID, &discordgo.MessageSend{
			Content: fmt.Sprintf("Your generated video (%s): %s", payload.Prompt, absolute),
			Files:   []*discordgo.File{{Name: name, ContentType: contentType, Reader: bytes.NewReader(data)}},
		})
		if sendErr == nil {
			_, _ = s.FollowupMessageCreate(i.Interaction, true, &discordgo.WebhookParams{Content: "The video was sent to your DMs.", Flags: discordgo.MessageFlagsEphemeral})
			return
		}
	}
	_, _ = s.ChannelMessageSend(dm.ID, fmt.Sprintf("Your generated video (%s): %s", payload.Prompt, absolute))
	_, _ = s.FollowupMessageCreate(i.Interaction, true, &discordgo.WebhookParams{Content: "The video link was sent to your DMs.", Flags: discordgo.MessageFlagsEphemeral})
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
