package discordbot

import (
	"fmt"
	"log"
	"strings"

	"github.com/bwmarrin/discordgo"
)

const discordInstructionMarker = "discordbot-instructions-v1"

// ensurePinnedInstructionEmbeds keeps the configured media channels usable for
// new members without creating a new pin on every gateway reconnect.
func (b *Bot) ensurePinnedInstructionEmbeds(s *discordgo.Session, settings Settings) {
	channels := []struct {
		id      string
		title   string
		content string
	}{
		{
			id:      settings.ChatChannelID,
			title:   "Chat channel",
			content: "Send normal messages here to receive AI replies.",
		},
		{
			id:      settings.ImageChannelID,
			title:   "Image channel",
			content: fmt.Sprintf("Use `%simagine <prompt>` here to generate an image.", settings.Prefix),
		},
		{
			id:      settings.VideoChannelID,
			title:   "Video channel",
			content: fmt.Sprintf("Use `%svideo <prompt>` or `%svideo-start <prompt>` with an image attachment for video generation.", settings.Prefix, settings.Prefix),
		},
	}

	seen := make(map[string]bool)
	for _, channel := range channels {
		channel.id = strings.TrimSpace(channel.id)
		if channel.id == "" || seen[channel.id] {
			continue
		}
		seen[channel.id] = true

		pinned, err := s.ChannelMessagesPinned(channel.id)
		if err != nil {
			log.Printf("Discord instruction pin lookup failed for channel %s: %v", channel.id, err)
			continue
		}
		alreadyPinned := false
		for _, message := range pinned {
			if message == nil {
				continue
			}
			markerFound := strings.Contains(message.Content, discordInstructionMarker)
			for _, embed := range message.Embeds {
				if embed != nil && strings.Contains(embed.Description, discordInstructionMarker) {
					markerFound = true
				}
			}
			if markerFound {
				alreadyPinned = true
				break
			}
		}
		if alreadyPinned {
			continue
		}

		message, err := s.ChannelMessageSendEmbed(channel.id, &discordgo.MessageEmbed{
			Title:       channel.title,
			Description: channel.content + "\n\n`" + discordInstructionMarker + "`",
			Color:       settings.EmbedColor,
		})
		if err != nil {
			log.Printf("Discord instruction message failed for channel %s: %v", channel.id, err)
			continue
		}
		if err := s.ChannelMessagePin(channel.id, message.ID); err != nil {
			log.Printf("Discord instruction pin failed for channel %s: %v", channel.id, err)
		}
	}
}
