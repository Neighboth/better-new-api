package discordbot

import (
	"time"

	"github.com/bwmarrin/discordgo"
)

type chatBranch struct {
	Owner, Channel, Guild string
	History               []MessageHistory
	CreatedAt             time.Time
}

func (b *Bot) replyBranch(message *discordgo.Message, botID string) (chatBranch, bool) {
	if message == nil || message.Author == nil || message.MessageReference == nil {
		return chatBranch{}, false
	}
	ref := message.MessageReference
	if (ref.ChannelID != "" && ref.ChannelID != message.ChannelID) || (ref.GuildID != "" && ref.GuildID != message.GuildID) {
		return chatBranch{}, false
	}
	if quoted := message.ReferencedMessage; quoted != nil && (quoted.ID != ref.MessageID || quoted.Author == nil || !quoted.Author.Bot || quoted.Author.ID != botID) {
		return chatBranch{}, false
	}
	b.historyMu.RLock()
	defer b.historyMu.RUnlock()
	branch, ok := b.chatBranches[ref.MessageID]
	ok = ok && branch.Owner == message.Author.ID && branch.Channel == message.ChannelID && branch.Guild == message.GuildID && time.Since(branch.CreatedAt) < 30*24*time.Hour
	return branch, ok
}

func (b *Bot) rememberChatReply(id string, message *discordgo.Message, history []MessageHistory, epoch uint64) {
	b.historyMu.Lock()
	defer b.historyMu.Unlock()
	userKey := message.Author.ID + "@" + message.ChannelID
	if b.historyEpoch[userKey] != epoch {
		return // A reset before delivery completes also invalidates the reply.
	}
	if b.chatBranches == nil {
		b.chatBranches = make(map[string]chatBranch)
	}
	for key, branch := range b.chatBranches {
		if time.Since(branch.CreatedAt) >= 30*24*time.Hour {
			delete(b.chatBranches, key)
		}
	}
	if len(b.chatBranches) >= 4096 {
		oldestID := ""
		var oldest time.Time
		for key, branch := range b.chatBranches {
			if oldestID == "" || branch.CreatedAt.Before(oldest) {
				oldestID, oldest = key, branch.CreatedAt
			}
		}
		delete(b.chatBranches, oldestID)
	}
	if len(history) > 40 {
		history = history[len(history)-40:]
	}
	history = append([]MessageHistory(nil), history...)
	b.chatBranches[id] = chatBranch{Owner: message.Author.ID, Channel: message.ChannelID, Guild: message.GuildID, History: history, CreatedAt: time.Now()}
	if b.UserHistory == nil {
		b.UserHistory = make(map[string][]MessageHistory)
	}
	b.UserHistory[userKey] = history // last completed branch, never an implicit prompt source
}
