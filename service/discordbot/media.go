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
	"path"
	"regexp"
	"strings"
	"time"

	"github.com/QuantumNous/new-api/relaykit/dto"
	"github.com/QuantumNous/new-api/service"
	"github.com/bwmarrin/discordgo"
)

// Hold a slot through download, submission, polling and delivery. discordgo
// dispatches handlers asynchronously; no extra queued goroutine is needed.
var mediaSlots = make(chan struct{}, 4)
var publicTaskID = regexp.MustCompile(`^task_[a-zA-Z0-9_-]{1,128}$`)

type mediaCommand struct {
	channel, user, prompt string
	video, start, invalid bool
	images                []string
	interaction           *discordgo.InteractionCreate
	reference             *discordgo.MessageReference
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
	if m.interaction != nil {
		err = s.InteractionRespond(m.interaction.Interaction, &discordgo.InteractionResponse{Type: discordgo.InteractionResponseDeferredChannelMessageWithSource})
	} else {
		_, err = sendPanelReply(s, m.channel, m.reference, textDisplay("Processing your request…"))
	}
	if err != nil {
		return
	}
	file, err := b.runMedia(m, settings)
	if b.ctx.Err() != nil {
		return
	}
	var files []*discordgo.File
	content := "Image ready."
	if m.video {
		content = "Video ready."
	}
	if err != nil {
		content = err.Error()
	} else {
		files = []*discordgo.File{file}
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

func (b *Bot) runMedia(m mediaCommand, settings Settings) (*discordgo.File, error) {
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
		return relay.video(buildVideoRequest(settings.VideoModel, m.prompt, frame, images))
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
	return &discordgo.File{Name: "image" + ext, ContentType: mime, Reader: bytes.NewReader(data)}, nil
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

func (l *localRelay) video(payload map[string]any) (*discordgo.File, error) {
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
			return &discordgo.File{Name: "video." + ext, ContentType: "video/" + ext, Reader: bytes.NewReader(data)}, nil
		case "queued", "pending", "submitted", "in_progress", "processing", "running":
		default:
			return nil, errors.New("Video generation failed.")
		}
	}
	return nil, errors.New("Video is still processing. Check the task before resubmitting.")
}
