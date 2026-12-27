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
			Flags discordgo.MessageFlags `json:"flags"`
		} `json:"data"`
	}
	require.NoError(t, common.UnmarshalJsonStr((*replies)[0], &response))
	require.NotNil(t, response.Data)
	require.NotZero(t, response.Data.Flags&discordgo.MessageFlagsEphemeral)
	// The /link panel is an embed-like Components V2 container with a link
	// button; the code appears once in the URL and once as the copyable code.
	parts := regexp.MustCompile(`https://dashboard\.example/profile#discord-link=([A-Za-z0-9_-]{43})`).FindStringSubmatch((*replies)[0])
	require.Len(t, parts, 2)
	assert.Equal(t, 2, strings.Count((*replies)[0], parts[1]))
	assert.Contains(t, (*replies)[0], `"components"`)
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

func TestDiscordLinkCodeBindsDirectlyWithoutOAuth(t *testing.T) {
	_, _, _ = discordRelayFixture(t, func(w http.ResponseWriter, r *http.Request) {})
	require.NoError(t, model.DB.AutoMigrate(&model.AuthFlow{}, &model.Option{}, &model.User{}))
	require.NoError(t, model.DB.Create(&[]model.Option{{Key: "discord.enabled", Value: "true"}, {Key: "discord_bot.enabled", Value: "true"}}).Error)
	require.NoError(t, model.DB.Create(&[]model.User{{Id: 77, Username: "site-user", Status: common.UserStatusEnabled, AffCode: "u"}}).Error)
	code, _, err := model.CreateAuthFlow(model.AuthFlowCreate{
		Purpose: model.AuthFlowPurposeDiscordLink, Provider: "discord", Intent: model.AuthFlowIntentBind,
		Payload: "1234567890", ExpiresAt: time.Now().Add(time.Minute),
	})
	require.NoError(t, err)
	discordID, err := model.BindDiscordByLinkCode(77, code)
	require.NoError(t, err)
	assert.Equal(t, "1234567890", discordID)
	var user model.User
	require.NoError(t, model.DB.First(&user, 77).Error)
	assert.Equal(t, "1234567890", user.DiscordId)
	// The code is single-use and a bound identity cannot be claimed again.
	other, _, err := model.CreateAuthFlow(model.AuthFlowCreate{
		Purpose: model.AuthFlowPurposeDiscordLink, Provider: "discord", Intent: model.AuthFlowIntentBind,
		Payload: "1234567890", ExpiresAt: time.Now().Add(time.Minute),
	})
	require.NoError(t, err)
	require.NoError(t, model.DB.Create(&model.User{Id: 78, Username: "other", Status: common.UserStatusEnabled, AffCode: "v"}).Error)
	_, err = model.BindDiscordByLinkCode(78, other)
	assert.ErrorIs(t, err, model.ErrDiscordAlreadyBound)
}
