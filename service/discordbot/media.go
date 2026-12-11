package discordbot

import (
	"bytes"
	"fmt"
	"strings"
	"time"

	"github.com/bwmarrin/discordgo"
)

const maxDiscordAttachmentBytes = 24 << 20

const discordVideoRelayPath = "/v1/videos"

type videoGenerationResponse struct {
	ID       string `json:"id"`
	TaskID   string `json:"task_id"`
	Status   string `json:"status"`
	Progress int    `json:"progress"`
	Error    *struct {
		Message string `json:"message"`
	} `json:"error"`
}

func (b *Bot) generateVideo(s *discordgo.Session, m *discordgo.MessageCreate, prompt string, settings Settings, useStartFrame bool) {
	reply := func(text string) {
		if _, err := sendPanelReply(s, m.ChannelID, &discordgo.MessageReference{
			MessageID: m.ID,
			ChannelID: m.ChannelID,
			GuildID:   m.GuildID,
		}, textDisplay(text)); err != nil {
			_, _ = s.ChannelMessageSend(m.ChannelID, text)
		}
	}

	if settings.VideoChannelID != "" && m.ChannelID != settings.VideoChannelID {
		reply("Video commands are only enabled in the configured video channel.")
		return
	}
	if !settings.VideoEnabled {
		reply("Video generation is disabled by the administrator.")
		return
	}
	if strings.TrimSpace(settings.VideoModel) == "" {
		reply("No Discord video model is configured.")
		return
	}
	if strings.TrimSpace(prompt) == "" {
		reply("Usage: `" + settings.Prefix + "video <prompt> [start-frame-attachment]`")
		return
	}
	if !b.userIsLinked(m.Author.ID) && settings.OnlyLinkedAccounts {
		reply("Your Discord account is not linked to a site account.")
		return
	}

	startFrame := ""
	references := videoReferenceImageURLs(m.Attachments)
	if useStartFrame {
		if len(references) > 0 {
			startFrame = references[0]
		}
		if startFrame == "" {
			reply("Attach an image to use as the video's starting frame.")
			return
		}
	}

	if _, err := sendPanelReply(s, m.ChannelID, &discordgo.MessageReference{
		MessageID: m.ID,
		ChannelID: m.ChannelID,
		GuildID:   m.GuildID,
	}, textDisplay("Video generation started. I will post the result here when it is ready.")); err != nil {
		return
	}

	request := buildVideoRequest(settings.VideoModel, prompt, startFrame, references)

	var response videoGenerationResponse
	if err := postToLocalRelay(discordVideoRelayPath, request, &response); err != nil {
		reply("Video generation failed: " + err.Error())
		return
	}
	if response.Error != nil && response.Error.Message != "" {
		reply("Video generation failed: " + response.Error.Message)
		return
	}
	taskID := response.ID
	if taskID == "" {
		taskID = response.TaskID
	}
	if taskID == "" {
		reply("Video generation failed: the relay did not return a task ID.")
		return
	}

	go b.waitForVideo(s, m, taskID, prompt)
}

func (b *Bot) waitForVideo(s *discordgo.Session, m *discordgo.MessageCreate, taskID, prompt string) {
	const maxPolls = 120
	for poll := 0; poll < maxPolls; poll++ {
		var response videoGenerationResponse
		if err := getFromLocalRelay("/v1/videos/"+taskID, &response); err != nil {
			sendBotText(s, m.ChannelID, "Video status check failed: "+err.Error())
			return
		}
		switch strings.ToLower(response.Status) {
		case "completed", "succeeded", "success":
			if err := b.sendVideo(s, m, taskID, prompt); err != nil {
				sendBotText(s, m.ChannelID, "Video completed, but Discord rejected the upload: "+err.Error())
			}
			return
		case "failed", "error", "cancelled", "canceled":
			sendBotText(s, m.ChannelID, "Video generation failed.")
			return
		}
		if poll+1 < maxPolls {
			waitForVideoPoll()
		}
	}
	sendBotText(s, m.ChannelID, "Video generation is still processing upstream. Check the task in the web app.")
}

func (b *Bot) waitForVideoInteraction(s *discordgo.Session, i *discordgo.InteractionCreate, taskID, prompt string) {
	const maxPolls = 120
	for poll := 0; poll < maxPolls; poll++ {
		var response videoGenerationResponse
		if err := getFromLocalRelay("/v1/videos/"+taskID, &response); err != nil {
			_, _ = s.FollowupMessageCreate(i.Interaction, true, &discordgo.WebhookParams{Content: "❌ Video durumu alınamadı: " + err.Error()})
			return
		}
		switch strings.ToLower(response.Status) {
		case "completed", "succeeded", "success":
			video, contentType, err := getMediaFromLocalRelay("/v1/videos/" + taskID + "/content")
			if err != nil {
				_, _ = s.FollowupMessageCreate(i.Interaction, true, &discordgo.WebhookParams{Content: "❌ Video yüklenemedi: " + err.Error()})
				return
			}
			if len(video) == 0 || len(video) > maxDiscordAttachmentBytes {
				_, _ = s.FollowupMessageCreate(i.Interaction, true, &discordgo.WebhookParams{Content: "❌ Video Discord yükleme sınırını aşıyor."})
				return
			}
			if contentType == "" {
				contentType = "video/mp4"
			}
			_, _ = s.FollowupMessageCreate(i.Interaction, true, &discordgo.WebhookParams{
				Content: fmt.Sprintf("🎬 **Video hazır**\n`%s`", truncateText(prompt, 200)),
				Files:   []*discordgo.File{{Name: "video.mp4", ContentType: contentType, Reader: bytes.NewReader(video)}},
			})
			return
		case "failed", "error", "cancelled", "canceled":
			_, _ = s.FollowupMessageCreate(i.Interaction, true, &discordgo.WebhookParams{Content: "❌ Video üretimi başarısız oldu."})
			return
		}
		if poll+1 < maxPolls {
			waitForVideoPoll()
		}
	}
	_, _ = s.FollowupMessageCreate(i.Interaction, true, &discordgo.WebhookParams{Content: "Video hâlâ hazırlanıyor; web uygulamasından takip edebilirsiniz."})
}

func (b *Bot) sendVideo(s *discordgo.Session, m *discordgo.MessageCreate, taskID, prompt string) error {
	video, contentType, err := getMediaFromLocalRelay("/v1/videos/" + taskID + "/content")
	if err != nil {
		return err
	}
	if len(video) == 0 || len(video) > maxDiscordAttachmentBytes {
		return fmt.Errorf("video is empty or too large")
	}
	if contentType == "" {
		contentType = "video/mp4"
	}
	_, err = s.ChannelMessageSendComplex(m.ChannelID, &discordgo.MessageSend{
		Content: fmt.Sprintf("🎬 **Video ready**\n`%s`", truncateText(prompt, 200)),
		Files: []*discordgo.File{{
			Name:        "video.mp4",
			ContentType: contentType,
			Reader:      bytes.NewReader(video),
		}},
		Reference: &discordgo.MessageReference{MessageID: m.ID, ChannelID: m.ChannelID, GuildID: m.GuildID},
		AllowedMentions: &discordgo.MessageAllowedMentions{
			Parse: []discordgo.AllowedMentionType{},
		},
	})
	return err
}

func sendBotText(s *discordgo.Session, channelID, text string) {
	_, _ = sendPanel(s, channelID, textDisplay(text))
}

func isImageFilename(filename string) bool {
	filename = strings.ToLower(filename)
	return strings.HasSuffix(filename, ".png") || strings.HasSuffix(filename, ".jpg") || strings.HasSuffix(filename, ".jpeg") || strings.HasSuffix(filename, ".webp")
}

func isImageAttachment(contentType, filename string) bool {
	contentType = strings.ToLower(contentType)
	if contentType != "" {
		return strings.HasPrefix(contentType, "image/")
	}
	return isImageFilename(filename)
}

func videoReferenceImageURLs(attachments []*discordgo.MessageAttachment) []string {
	urls := make([]string, 0, len(attachments))
	for _, attachment := range attachments {
		if attachment == nil || attachment.URL == "" {
			continue
		}
		if isImageAttachment(attachment.ContentType, attachment.Filename) {
			urls = append(urls, attachment.URL)
		}
	}
	return urls
}

func buildVideoRequest(modelName, prompt, startFrame string, references []string) map[string]any {
	request := map[string]any{
		"model":  modelName,
		"prompt": prompt,
	}
	if startFrame != "" {
		request["start_frame"] = startFrame
		request["image_url"] = startFrame
	}
	if len(references) > 0 {
		request["reference_images"] = references
	}
	return request
}

func waitForVideoPoll() {
	time.Sleep(5 * time.Second)
}
