package middleware

import (
	"net/http"
	"strconv"

	"github.com/QuantumNous/new-api/service/discordbot"
	"github.com/gin-gonic/gin"
)

// Share a verification only within the same request, including aliases,
// fallback candidates and Studio's second validation before dispatch.
type modelMembership struct {
	userID int
	guild  string
	status discordbot.Membership
}

func ModelAccessAllowed(c *gin.Context, name string, respond bool) bool {
	cfg := discordbot.CurrentModelGate()
	if !cfg.IsModelGated(name) {
		return true
	}
	uid := c.GetInt("id")
	const key = "model_gate_membership"
	value, _ := c.Get(key)
	check, ok := value.(modelMembership)
	if !ok || check.userID != uid || check.guild != cfg.GuildID || !cfg.Active {
		check = modelMembership{uid, cfg.GuildID, cfg.Membership(c.Request.Context(), uid)}
		c.Set(key, check)
	}
	if check.status.Member {
		return true
	}
	if !respond {
		return false
	}
	if check.status.CheckError != "" {
		if seconds := discordbot.GateRetryAfter(); seconds > 0 {
			c.Header("Retry-After", strconv.FormatInt(seconds, 10))
		}
		c.AbortWithStatusJSON(http.StatusServiceUnavailable, gin.H{"error": gin.H{"code": check.status.CheckError, "type": "service_unavailable", "message": "Discord membership verification is unavailable. Please try again later."}})
		return false
	}
	msg := "You must link your Discord account and join our Discord server to use this model."
	if check.status.Linked {
		msg = "You must join our Discord server to use this model."
	}
	c.AbortWithStatusJSON(http.StatusForbidden, gin.H{
		"error":        gin.H{"message": msg, "type": "studio_discord_gate_required", "code": "STUDIO_DISCORD_GATE_REQUIRED"},
		"discord_gate": gin.H{"active": true, "gated_models": []string{name}, "invite_url": cfg.InviteURL, "guild_id": cfg.GuildID, "discord_client_id": cfg.DiscordClientID, "discord_linked": check.status.Linked, "in_server": false},
	})
	return false
}
