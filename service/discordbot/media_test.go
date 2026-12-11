package discordbot

import (
	"testing"

	"github.com/bwmarrin/discordgo"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestBuildVideoRequestIncludesPromptAndReferences(t *testing.T) {
	request := buildVideoRequest("video-model", "a red kite", "https://cdn.test/start.png", []string{
		"https://cdn.test/start.png",
		"https://cdn.test/clip.mp4",
	})

	assert.Equal(t, "video-model", request["model"])
	assert.Equal(t, "a red kite", request["prompt"])
	assert.Equal(t, "https://cdn.test/start.png", request["start_frame"])
	assert.Equal(t, "https://cdn.test/start.png", request["image_url"])
	assert.Equal(t, []string{"https://cdn.test/start.png", "https://cdn.test/clip.mp4"}, request["reference_images"])
}

func TestVideoReferenceImageURLsKeepsOnlyImages(t *testing.T) {
	attachments := []*discordgo.MessageAttachment{
		{URL: "https://cdn.test/image", Filename: "frame.PNG", ContentType: ""},
		{URL: "https://cdn.test/video", Filename: "clip.bin", ContentType: "video/mp4"},
		{URL: "https://cdn.test/text", Filename: "notes.txt", ContentType: "text/plain"},
		{URL: "", Filename: "missing.png", ContentType: "image/png"},
		nil,
	}

	require.Equal(t, []string{
		"https://cdn.test/image",
	}, videoReferenceImageURLs(attachments))
}

func TestVideoInteractionInputReadsPromptAndImageAttachment(t *testing.T) {
	data := discordgo.ApplicationCommandInteractionData{
		Options: []*discordgo.ApplicationCommandInteractionDataOption{
			{Name: "prompt", Type: discordgo.ApplicationCommandOptionString, Value: "  a calm ocean  "},
			{Name: "start_frame", Type: discordgo.ApplicationCommandOptionAttachment, Value: "attachment-1"},
		},
		Resolved: &discordgo.ApplicationCommandInteractionDataResolved{
			Attachments: map[string]*discordgo.MessageAttachment{
				"attachment-1": {URL: "https://cdn.test/frame.jpg", Filename: "frame.jpg", ContentType: "image/jpeg"},
			},
		},
	}

	prompt, startFrame, hasStartFrame := videoInteractionInput(data)
	assert.Equal(t, "a calm ocean", prompt)
	assert.Equal(t, "https://cdn.test/frame.jpg", startFrame)
	assert.True(t, hasStartFrame)
}

func TestVideoInteractionInputRejectsVideoAsStartFrame(t *testing.T) {
	data := discordgo.ApplicationCommandInteractionData{
		Options: []*discordgo.ApplicationCommandInteractionDataOption{
			{Name: "prompt", Type: discordgo.ApplicationCommandOptionString, Value: "a calm ocean"},
			{Name: "start_frame", Type: discordgo.ApplicationCommandOptionAttachment, Value: "attachment-2"},
		},
		Resolved: &discordgo.ApplicationCommandInteractionDataResolved{
			Attachments: map[string]*discordgo.MessageAttachment{
				"attachment-2": {URL: "https://cdn.test/clip.mp4", Filename: "clip.mp4", ContentType: "video/mp4"},
			},
		},
	}

	prompt, startFrame, hasStartFrame := videoInteractionInput(data)
	assert.Equal(t, "a calm ocean", prompt)
	assert.Empty(t, startFrame)
	assert.True(t, hasStartFrame)
}
