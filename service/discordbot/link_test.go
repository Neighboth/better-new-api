package discordbot

import (
	"net/http"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/setting/system_setting"
	"github.com/bwmarrin/discordgo"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestDiscordLinkIsPrivateSingleUseAndExpires(t *testing.T) {
	b, m, replies := discordRelayFixture(t, func(w http.ResponseWriter, r *http.Request) { t.Error("link must not use relay") })
	require.NoError(t, model.DB.AutoMigrate(&model.AuthFlow{}, &model.Option{}))
	require.NoError(t, model.DB.Create(&[]model.Option{{Key: "discord.enabled", Value: "true"}, {Key: "discord_bot.enabled", Value: "true"}}).Error)
	old := system_setting.ServerAddress
	t.Cleanup(func() { system_setting.ServerAddress = old })
	system_setting.ServerAddress = "https://dashboard.example/"
	m.Author.ID = "1234567890"
	i := &discordgo.InteractionCreate{Interaction: &discordgo.Interaction{Type: discordgo.InteractionApplicationCommand, ID: "42", AppID: "7", Token: "fixture", ChannelID: m.ChannelID, Member: &discordgo.Member{User: m.Author}, Data: discordgo.ApplicationCommandInteractionData{Name: "link"}}}
	b.HandleInteraction(b.Session, i)
	require.Len(t, *replies, 1)
	var response struct {
		Data *struct {
			Content string
			Flags   discordgo.MessageFlags
		}
	}
	require.NoError(t, common.UnmarshalJsonStr((*replies)[0], &response))
	require.NotNil(t, response.Data)
	require.NotZero(t, response.Data.Flags&discordgo.MessageFlagsEphemeral)
	parts := regexp.MustCompile(`https://dashboard\.example/profile#discord-link=([A-Za-z0-9_-]{43})`).FindStringSubmatch(response.Data.Content)
	require.Len(t, parts, 2)
	assert.Equal(t, 2, strings.Count(response.Data.Content, parts[1]))
	var row model.AuthFlow
	require.NoError(t, model.DB.First(&row).Error)
	assert.NotContains(t, row.Payload, parts[1])
	assert.NotEqual(t, parts[1], row.TokenHash)
	assert.WithinDuration(t, time.Now().Add(5*time.Minute), row.ExpiresAt, 3*time.Second)
	flow, err := model.ConsumeAuthFlow(parts[1], model.AuthFlowMatch{Purpose: "discord_link", Provider: "discord", Intent: "bind"})
	require.NoError(t, err)
	assert.Equal(t, m.Author.ID, flow.Payload)
	_, err = model.ConsumeAuthFlow(parts[1], model.AuthFlowMatch{Purpose: "discord_link"})
	assert.ErrorIs(t, err, model.ErrAuthFlowConsumed)
	system_setting.ServerAddress = "http://dashboard.example"
	b.HandleInteraction(b.Session, i)
	require.Len(t, *replies, 2)
	assert.NotContains(t, (*replies)[1], "#discord-link=")
}
