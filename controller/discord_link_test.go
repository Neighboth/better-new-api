package controller

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/i18n"
	"github.com/QuantumNous/new-api/middleware"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/oauth"
	"github.com/QuantumNous/new-api/service"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type discordLinkProvider struct {
	authFlowTestOAuthProvider
	id string
}

func (p *discordLinkProvider) GetUserInfo(context.Context, *oauth.OAuthToken) (*oauth.OAuthUser, error) {
	return &oauth.OAuthUser{ProviderUserID: p.id, Username: "fixture"}, nil
}
func (*discordLinkProvider) ProviderUserIDColumn() string { return "discord_id" }

func TestDiscordLinkResumeAfterExternalLoginKeepsOriginalExpiryAndIdentity(t *testing.T) {
	setupAuthFlowControllerTest(t)
	require.NoError(t, model.DB.AutoMigrate(&model.Option{}))
	require.NoError(t, model.DB.Create(&[]model.Option{{Key: "discord.enabled", Value: "true"}, {Key: "discord_bot.enabled", Value: "true"}}).Error)
	expires := time.Now().Add(time.Minute)
	link, _, err := model.CreateAuthFlow(model.AuthFlowCreate{Purpose: "discord_link", Provider: "discord", Intent: "bind", Payload: "101", ExpiresAt: expires})
	require.NoError(t, err)
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request = httptest.NewRequest(http.MethodPost, "/api/oauth/state", strings.NewReader(`{"provider":"auth-flow-test","intent":"login","resume_discord_link":"`+link+`"}`))
	GenerateOAuthCode(c)
	var start struct {
		Data struct {
			Token string `json:"flow_token"`
		}
	}
	require.NoError(t, common.Unmarshal(w.Body.Bytes(), &start))
	flow, err := model.ConsumeAuthFlow(start.Data.Token, model.AuthFlowMatch{Purpose: "oauth", Provider: "auth-flow-test", Intent: "login"})
	require.NoError(t, err)
	assert.NotContains(t, flow.Payload, link)
	match := model.AuthFlowMatch{Purpose: "discord_link", Provider: "discord", Intent: "bind"}
	_, err = model.GetAuthFlow(link, match)
	require.ErrorIs(t, err, model.ErrAuthFlowConsumed)
	var payload oauthFlowPayload
	require.NoError(t, common.UnmarshalJsonStr(flow.Payload, &payload))
	resumed := payload.resumeDiscordLink()
	require.NotEmpty(t, resumed)
	assert.NotEqual(t, link, resumed)
	continued, err := model.ConsumeAuthFlow(resumed, match)
	require.NoError(t, err)
	assert.Equal(t, "101", continued.Payload)
	assert.False(t, continued.ExpiresAt.After(expires))
}

func TestDiscordLinkRequiresMatchingOAuthAndLiveSession(t *testing.T) {
	setupAuthFlowControllerTest(t)
	require.NoError(t, i18n.Init())
	previous := oauth.GetProvider("discord")
	provider := &discordLinkProvider{id: "101"}
	oauth.Register("discord", provider)
	t.Cleanup(func() { oauth.Register("discord", previous) })
	oldRedis := common.RedisEnabled
	common.RedisEnabled = false
	t.Cleanup(func() { common.RedisEnabled = oldRedis })
	require.NoError(t, model.DB.AutoMigrate(&model.Option{}, &model.User{}, &model.UserSession{}))
	require.NoError(t, model.DB.Create(&[]model.Option{{Key: "discord.enabled", Value: "true"}, {Key: "discord_bot.enabled", Value: "true"}}).Error)
	require.NoError(t, model.DB.Create(&[]model.User{{Id: 42, Username: "alice", AffCode: "a"}, {Id: 43, Username: "bob", AffCode: "b"}}).Error)
	login := func(id int) string {
		bundle, err := service.CreateLoginSession(id, "fixture", "127.0.0.1", "test")
		require.NoError(t, err)
		return "Bearer " + bundle.AccessToken
	}
	one, other, bob := login(42), login(42), login(43)
	session := one
	router := gin.New()
	router.Use(middleware.TryUserAuth())
	router.POST("/api/oauth/state", GenerateOAuthCode)
	router.GET("/api/oauth/:provider", HandleOAuth)
	newCode := func() string {
		code, _, err := model.CreateAuthFlow(model.AuthFlowCreate{Purpose: "discord_link", Provider: "discord", Intent: "bind", Payload: "101", ExpiresAt: time.Now().Add(time.Minute)})
		require.NoError(t, err)
		return code
	}
	start := func(code, provider, intent string) string {
		r := httptest.NewRequest(http.MethodPost, "/api/oauth/state", strings.NewReader(`{"provider":"`+provider+`","intent":"`+intent+`","discord_link_code":"`+code+`"}`))
		r.Header.Set("Authorization", session)
		w := httptest.NewRecorder()
		router.ServeHTTP(w, r)
		var response struct {
			Data struct {
				Token string `json:"flow_token"`
			} `json:"data"`
		}
		require.NoError(t, common.Unmarshal(w.Body.Bytes(), &response))
		if code != "" {
			assert.NotContains(t, w.Body.String(), code)
		}
		return response.Data.Token
	}
	finish := func(state string) bool {
		r := httptest.NewRequest(http.MethodGet, "/api/oauth/discord?state="+state+"&code=fixture", nil)
		r.Header.Set("Authorization", session)
		w := httptest.NewRecorder()
		router.ServeHTTP(w, r)
		var response struct {
			Success bool `json:"success"`
		}
		require.NoError(t, common.Unmarshal(w.Body.Bytes(), &response))
		return response.Success
	}
	code := newCode()
	assert.Empty(t, start(code, "discord", "login"))
	assert.Empty(t, start(code, "auth-flow-test", "bind"))
	assert.Empty(t, start("expired", "discord", "bind"))
	stale := newCode()
	require.NoError(t, model.DB.Model(&model.AuthFlow{}).Where("purpose = ?", "discord_link").Update("expires_at", time.Now().Add(-time.Minute)).Error)
	assert.Empty(t, start(stale, "discord", "bind"))
	code = newCode()
	session = ""
	assert.Empty(t, start(code, "discord", "bind"))
	session = one
	state := start(code, "discord", "bind")
	require.NotEmpty(t, state)
	assert.Empty(t, start(code, "discord", "bind"))
	session = other
	assert.False(t, finish(state))
	session = one
	provider.id = "202"
	assert.False(t, finish(state))
	provider.id = "101"
	assert.False(t, finish(state))
	var current model.User
	require.NoError(t, model.DB.First(&current, 42).Error)
	assert.Empty(t, current.DiscordId)
	state = start(newCode(), "discord", "bind")
	require.NotEmpty(t, state)
	require.NoError(t, model.DB.Model(&model.Option{Key: "discord_bot.enabled"}).Update("value", "false").Error)
	assert.False(t, finish(state))
	assert.Empty(t, start(newCode(), "discord", "bind"))
	require.NoError(t, model.DB.Model(&model.Option{Key: "discord_bot.enabled"}).Update("value", "true").Error)
	state = start(newCode(), "discord", "bind")
	require.NotEmpty(t, state)
	require.True(t, finish(state))
	assert.False(t, finish(state))
	provider.id = "202"
	assert.False(t, finish(start("", "discord", "bind")), "do not replace an existing binding")
	session = bob
	provider.id = "101"
	assert.False(t, finish(start("", "discord", "bind")), "do not assign an existing identity twice")
	require.NoError(t, model.DB.First(&current, 42).Error)
	assert.Equal(t, "101", current.DiscordId)
	var second model.User
	require.NoError(t, model.DB.First(&second, 43).Error)
	assert.Empty(t, second.DiscordId)
	provider.id = "303"
	require.True(t, finish(start("", "discord", "bind")), "ordinary profile OAuth remains available")
}
