package controller

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"sort"
	"strings"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	"github.com/gin-gonic/gin"
)

// Discord bot settings use dropdowns populated from the Discord API instead of
// raw IDs. The bot token stays on the server; these endpoints are admin-only
// (registered under /api/option) and only return names and snowflake IDs.

var discordGuildIDPattern = regexp.MustCompile(`^[0-9]{17,20}$`)

type discordOptionEntry struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	Type     int    `json:"type,omitempty"`
	Color    int    `json:"color,omitempty"`
	Position int    `json:"position,omitempty"`
}

func discordBotAPIToken() string {
	common.OptionMapRWMutex.RLock()
	defer common.OptionMapRWMutex.RUnlock()
	return model.DiscordBotToken(common.OptionMap)
}

func discordBotAPIGet(ctx context.Context, path string, out any) (int, error) {
	token := discordBotAPIToken()
	if token == "" {
		return 0, errors.New("Discord bot token is not configured")
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "https://discord.com/api/v10/"+path, nil)
	if err != nil {
		return 0, err
	}
	req.Header.Set("Authorization", "Bot "+token)
	req.Header.Set("User-Agent", "BetterNewAPI-DiscordBot/1.0")
	client := http.Client{Timeout: 10 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		return 0, errors.New("Discord API is unavailable")
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return resp.StatusCode, errors.New("Discord API request failed")
	}
	const limit = 1 << 20
	body, err := io.ReadAll(io.LimitReader(resp.Body, limit+1))
	if err != nil || len(body) > limit || common.Unmarshal(body, out) != nil {
		return 0, errors.New("invalid Discord API response")
	}
	return resp.StatusCode, nil
}

func discordResourceError(c *gin.Context, status int, err error) {
	code := "DISCORD_UNAVAILABLE"
	if status == http.StatusForbidden || status == http.StatusUnauthorized {
		code = "DISCORD_PERMISSION_DENIED"
	}
	c.JSON(http.StatusOK, gin.H{"success": false, "message": err.Error(), "code": code})
}

func discordBotTargetGuild(c *gin.Context) (string, bool) {
	guildID := strings.TrimSpace(c.Query("guild_id"))
	if guildID == "" {
		common.OptionMapRWMutex.RLock()
		guildID = strings.TrimSpace(common.OptionMap["discord_bot.guild_id"])
		common.OptionMapRWMutex.RUnlock()
	}
	if guildID != "" && !discordGuildIDPattern.MatchString(guildID) {
		return "", false
	}
	return guildID, true
}

// GetDiscordBotGuilds lists the servers the bot is a member of.
func GetDiscordBotGuilds(c *gin.Context) {
	var guilds []struct {
		ID   string `json:"id"`
		Name string `json:"name"`
	}
	if status, err := discordBotAPIGet(c.Request.Context(), "users/@me/guilds", &guilds); err != nil {
		discordResourceError(c, status, err)
		return
	}
	entries := make([]discordOptionEntry, 0, len(guilds))
	for _, guild := range guilds {
		if guild.ID != "" {
			entries = append(entries, discordOptionEntry{ID: guild.ID, Name: guild.Name})
		}
	}
	sort.Slice(entries, func(i, j int) bool { return entries[i].Name < entries[j].Name })
	c.JSON(http.StatusOK, gin.H{"success": true, "data": entries})
}

// GetDiscordBotChannels lists the text-capable channels of one guild.
func GetDiscordBotChannels(c *gin.Context) {
	guildID, ok := discordBotTargetGuild(c)
	if !ok {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": "invalid Discord Server ID"})
		return
	}
	if guildID == "" {
		c.JSON(http.StatusOK, gin.H{"success": true, "data": []discordOptionEntry{}})
		return
	}
	var channels []struct {
		ID       string `json:"id"`
		Name     string `json:"name"`
		Type     int    `json:"type"`
		Position int    `json:"position"`
	}
	if status, err := discordBotAPIGet(c.Request.Context(), "guilds/"+url.PathEscape(guildID)+"/channels", &channels); err != nil {
		discordResourceError(c, status, err)
		return
	}
	entries := make([]discordOptionEntry, 0, len(channels))
	for _, channel := range channels {
		// 0 text, 5 announcement, 15 forum, 16 media are usable for bot channels.
		switch channel.Type {
		case 0, 5, 15, 16:
		default:
			continue
		}
		entries = append(entries, discordOptionEntry{ID: channel.ID, Name: channel.Name, Type: channel.Type, Position: channel.Position})
	}
	sort.Slice(entries, func(i, j int) bool {
		if entries[i].Position != entries[j].Position {
			return entries[i].Position < entries[j].Position
		}
		return entries[i].Name < entries[j].Name
	})
	c.JSON(http.StatusOK, gin.H{"success": true, "data": entries})
}

// GetDiscordBotRoles lists the roles of one guild for the role whitelists.
func GetDiscordBotRoles(c *gin.Context) {
	guildID, ok := discordBotTargetGuild(c)
	if !ok {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": "invalid Discord Server ID"})
		return
	}
	if guildID == "" {
		c.JSON(http.StatusOK, gin.H{"success": true, "data": []discordOptionEntry{}})
		return
	}
	var roles []struct {
		ID       string `json:"id"`
		Name     string `json:"name"`
		Color    int    `json:"color"`
		Position int    `json:"position"`
	}
	if status, err := discordBotAPIGet(c.Request.Context(), "guilds/"+url.PathEscape(guildID)+"/roles", &roles); err != nil {
		discordResourceError(c, status, err)
		return
	}
	entries := make([]discordOptionEntry, 0, len(roles))
	for _, role := range roles {
		if role.ID == "" || role.ID == guildID {
			continue // skip @everyone
		}
		entries = append(entries, discordOptionEntry{ID: role.ID, Name: role.Name, Color: role.Color, Position: role.Position})
	}
	sort.Slice(entries, func(i, j int) bool {
		if entries[i].Position != entries[j].Position {
			return entries[i].Position > entries[j].Position
		}
		return entries[i].Name < entries[j].Name
	})
	c.JSON(http.StatusOK, gin.H{"success": true, "data": entries})
}
