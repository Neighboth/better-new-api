package discordbot

import (
	"strings"

	"github.com/bwmarrin/discordgo"
)

const (
	languageOpenPrefix = "dlang:open:"
	languagePickPrefix = "dlang:pick:"
	memoryResetPrefix  = "dmemreset:"
)

func respondEphemeralText(s *discordgo.Session, i *discordgo.InteractionCreate, text string) {
	_ = s.InteractionRespond(i.Interaction, &discordgo.InteractionResponse{
		Type: discordgo.InteractionResponseChannelMessageWithSource,
		Data: &discordgo.InteractionResponseData{
			Content: text,
			Flags:   discordgo.MessageFlagsEphemeral,
		},
	})
}

// respondEphemeralUpdate replaces the interaction message (usually the
// ephemeral language picker) with the translated embed, falling back to V1.
func respondEphemeralUpdate(s *discordgo.Session, i *discordgo.InteractionCreate, components ...discordgo.MessageComponent) error {
	err := s.InteractionRespond(i.Interaction, &discordgo.InteractionResponse{
		Type: discordgo.InteractionResponseUpdateMessage,
		Data: &discordgo.InteractionResponseData{
			Components: []discordgo.MessageComponent{container(components...)},
			Flags:      discordgo.MessageFlagsIsComponentsV2 | discordgo.MessageFlagsEphemeral,
		},
	})
	if err == nil {
		return nil
	}
	embed, rows := extractV1(components)
	err = s.InteractionRespond(i.Interaction, &discordgo.InteractionResponse{
		Type: discordgo.InteractionResponseUpdateMessage,
		Data: &discordgo.InteractionResponseData{
			Embeds:     []*discordgo.MessageEmbed{embed},
			Components: rows,
			Flags:      discordgo.MessageFlagsEphemeral,
		},
	})
	if err == nil {
		return nil
	}
	return s.InteractionRespond(i.Interaction, &discordgo.InteractionResponse{
		Type: discordgo.InteractionResponseChannelMessageWithSource,
		Data: &discordgo.InteractionResponseData{
			Embeds:     []*discordgo.MessageEmbed{embed},
			Components: rows,
			Flags:      discordgo.MessageFlagsEphemeral,
		},
	})
}

// handleLanguageComponent serves the "Change Language" button and its language
// selector. Selecting one of the eight site languages re-renders the original
// embed in that language in a message only the clicker can see.
func (b *Bot) handleLanguageComponent(s *discordgo.Session, i *discordgo.InteractionCreate, customID string) {
	lang := currentSettings().Language
	if strings.HasPrefix(customID, languageOpenPrefix) {
		key := strings.TrimPrefix(customID, languageOpenPrefix)
		if _, ok := lookupEmbed(key); !ok {
			respondEphemeralText(s, i, botText(lang, "language.expired"))
			return
		}
		options := make([]discordgo.SelectMenuOption, 0, len(SiteLanguages))
		for _, language := range SiteLanguages {
			options = append(options, discordgo.SelectMenuOption{
				Label: language.Label,
				Value: language.Code,
			})
		}
		menu := discordgo.SelectMenu{
			MenuType:    discordgo.StringSelectMenu,
			CustomID:    languagePickPrefix + key,
			Placeholder: botText(lang, "language.placeholder"),
			Options:     options,
		}
		_ = s.InteractionRespond(i.Interaction, &discordgo.InteractionResponse{
			Type: discordgo.InteractionResponseChannelMessageWithSource,
			Data: &discordgo.InteractionResponseData{
				Content:    "**" + botText(lang, "language.title") + "**",
				Components: []discordgo.MessageComponent{actionRow(menu)},
				Flags:      discordgo.MessageFlagsEphemeral,
			},
		})
		return
	}
	key := strings.TrimPrefix(customID, languagePickPrefix)
	desc, ok := lookupEmbed(key)
	if !ok {
		respondEphemeralText(s, i, botText(lang, "language.expired"))
		return
	}
	selected := lang
	if data := i.MessageComponentData(); len(data.Values) > 0 {
		selected = NormalizeBotLanguage(data.Values[0])
	}
	_ = respondEphemeralUpdate(s, i, renderEmbed(key, desc, selected)...)
}

// handleMemoryReset resets only the memory of the user who received the reply
// (and only for the channel the button lives in).
func (b *Bot) handleMemoryReset(s *discordgo.Session, i *discordgo.InteractionCreate, customID string) {
	lang := currentSettings().Language
	owner := strings.TrimPrefix(customID, memoryResetPrefix)
	userID := interactionUserID(i)
	if owner == "" || userID == "" || userID != owner {
		respondEphemeralText(s, i, botText(lang, "memory.reset_denied"))
		return
	}
	channelID := i.ChannelID
	if i.Message != nil && i.Message.ChannelID != "" {
		channelID = i.Message.ChannelID
	}
	b.resetHistory(owner, channelID)
	respondEphemeralText(s, i, botText(lang, "memory.reset_done"))
}
