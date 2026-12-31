package discordbot

import (
	"io"
	"net/http"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/QuantumNous/new-api/common"
	"github.com/bwmarrin/discordgo"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestChatHandlerUsesCleanMentionsAndImmutableOwnedReplyBranches(t *testing.T) {
	var bodies [][]chatMessage
	b, m, replies := discordRelayFixture(t, func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Messages []chatMessage `json:"messages"`
		}
		require.NoError(t, common.DecodeJson(r.Body, &body))
		bodies = append(bodies, body.Messages[1:])
		_, _ = io.WriteString(w, `{"choices":[{"message":{"content":"answer"}}]}`)
	})
	chatSettings()
	m.Content = "<@7> first"
	b.messageCreate(b.Session, m)
	require.Len(t, *replies, 1)
	m.ID, m.Content = "22", "<@7> independent"
	b.messageCreate(b.Session, m)
	require.Len(t, bodies, 2)
	assert.Equal(t, []chatMessage{{Role: "user", Content: "independent"}}, bodies[1])
	// The fixture assigns distinct Discord message IDs: 21 is the first bot
	// answer and 22 is the second. Replying to 21 must continue the first
	// immutable branch, not the newer mention branch.
	m.ID, m.Content = "23", "follow first"
	m.MessageReference = &discordgo.MessageReference{MessageID: "21", ChannelID: "12", GuildID: "23"}
	m.ReferencedMessage = &discordgo.Message{ID: "21", Author: &discordgo.User{ID: "7", Bot: true}}
	b.messageCreate(b.Session, m)
	require.Len(t, bodies, 3)
	assert.Equal(t, []chatMessage{{Role: "user", Content: "first"}, {Role: "assistant", Content: "answer"}, {Role: "user", Content: "follow first"}}, bodies[2])

	m.ID, m.Content = "24", "follow second"
	m.MessageReference = &discordgo.MessageReference{MessageID: "22", ChannelID: "12", GuildID: "23"}
	m.ReferencedMessage = &discordgo.Message{ID: "22", Author: &discordgo.User{ID: "7", Bot: true}}
	b.messageCreate(b.Session, m)
	require.Len(t, bodies, 4)
	assert.Equal(t, []chatMessage{{Role: "user", Content: "independent"}, {Role: "assistant", Content: "answer"}, {Role: "user", Content: "follow second"}}, bodies[3])

	m.Author.ID, m.Content = "9", "not my history"
	b.messageCreate(b.Session, m)
	require.Len(t, bodies, 5)
	assert.Equal(t, []chatMessage{{Role: "user", Content: "not my history"}}, bodies[4])
	m.Author.ID, m.Content = "8", "not a bot reply"
	m.ReferencedMessage.Author = &discordgo.User{ID: "44"}
	b.messageCreate(b.Session, m)
	require.Len(t, bodies, 6)
	assert.Equal(t, []chatMessage{{Role: "user", Content: "not a bot reply"}}, bodies[5])
}

func TestChatHandlerDeliversMatchingButtonsAndTrimmedUnicodePanels(t *testing.T) {
	b, m, replies := discordRelayFixture(t, func(w http.ResponseWriter, r *http.Request) {
		data, err := common.Marshal(map[string]any{"choices": []any{map[string]any{"message": map[string]any{"content": "paragraph\n\n```go\nx := 1\n```\n\n "}}}})
		require.NoError(t, err)
		_, _ = w.Write(data)
	})
	chatSettings()
	m.Content = "<@7> hello"
	b.messageCreate(b.Session, m)
	require.Len(t, *replies, 1)
	var sent struct {
		Components []struct {
			Components []struct {
				Type       int                `json:"type"`
				Content    string             `json:"content"`
				Components []discordgo.Button `json:"components"`
			} `json:"components"`
		} `json:"components"`
	}
	require.NoError(t, common.UnmarshalJsonStr((*replies)[0], &sent))
	require.Len(t, sent.Components, 1)
	blocks := sent.Components[0].Components
	require.Len(t, blocks, 4)
	assert.Equal(t, "paragraph\n\n```go\nx := 1\n```", blocks[0].Content)
	require.Len(t, blocks[3].Components, 2)
	assert.Equal(t, blocks[3].Components[0].Style, blocks[3].Components[1].Style)
	require.NotNil(t, blocks[3].Components[1].Emoji)
	assert.Equal(t, "🌐", blocks[3].Components[1].Emoji.Name)
	embed, _ := extractV1([]discordgo.MessageComponent{textDisplay(strings.Repeat("界🙂", 2000) + "\n\n ")})
	assert.True(t, utf8.ValidString(embed.Description))
	assert.LessOrEqual(t, modelPromptLength(embed.Description), 4096)
	assert.False(t, strings.HasSuffix(field("Label", "value\n\n "), "\n\n "))
}

func TestChatChannelImplicitHistoryIsOwnedAndMentionOnlyDoesNotRelay(t *testing.T) {
	var bodies [][]chatMessage
	b, m, replies := discordRelayFixture(t, func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Messages []chatMessage `json:"messages"`
		}
		require.NoError(t, common.DecodeJson(r.Body, &body))
		bodies = append(bodies, body.Messages[1:])
		_, _ = io.WriteString(w, `{"choices":[{"message":{"content":"answer"}}]}`)
	})
	settings := chatSettings()
	settings.Language = "tr"
	setCurrentSettings(settings)
	m.Content = "<@7>"
	b.messageCreate(b.Session, m)
	require.Empty(t, bodies)
	require.Len(t, *replies, 1)
	assert.Contains(t, (*replies)[0], botText("tr", "chat.greeting"))
	m.Content = "first"
	b.messageCreate(b.Session, m)
	m.ID, m.Content = "22", "follow"
	b.messageCreate(b.Session, m)
	require.Len(t, bodies, 2)
	assert.Equal(t, []chatMessage{{Role: "user", Content: "first"}, {Role: "assistant", Content: "answer"}, {Role: "user", Content: "follow"}}, bodies[1])
	m.Author.ID, m.Content = "9", "another user"
	b.messageCreate(b.Session, m)
	require.Len(t, bodies, 3)
	assert.Equal(t, []chatMessage{{Role: "user", Content: "another user"}}, bodies[2])
	m.ChannelID, m.Content = "other", "outside"
	b.messageCreate(b.Session, m)
	require.Len(t, bodies, 3)
}
