package discordbot

import (
	"log"
	"time"

	"github.com/bwmarrin/discordgo"
)

// rejectBusyMedia never releases or cancels the user's original generation.
func (b *Bot) rejectBusyMedia(s *discordgo.Session, m mediaCommand, settings Settings) {
	text := botText(m.language(settings), "generation.busy")
	if m.interaction != nil {
		_ = respondPanel(s, m.interaction, textDisplay(text))
		return
	}
	warning, err := sendPanelReply(s, m.channel, m.reference, textDisplay(text))
	if err != nil {
		log.Printf("Discord busy warning failed: %v", err)
	}
	go func() {
		timer := time.NewTimer(5 * time.Second)
		defer timer.Stop()
		select {
		case <-b.ctx.Done():
			return
		case <-timer.C:
		}
		ids := []string{m.messageID}
		if warning != nil && warning.ID != m.messageID {
			ids = append(ids, warning.ID)
		}
		for _, id := range ids {
			if id != "" {
				if err := s.ChannelMessageDelete(m.channel, id); err != nil {
					log.Printf("Discord busy cleanup failed (channel %s, message %s): %v", m.channel, id, err)
				}
			}
		}
	}()
}
