package controller

import (
	"context"
	"net/http"
	"strings"

	"github.com/QuantumNous/new-api/middleware"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/service/discordbot"
	"github.com/gin-gonic/gin"
)

func validateModelAccessChanges(ctx context.Context, values map[string]string) error {
	cfg := discordbot.CurrentModelGate()
	models := strings.Join(cfg.GatedModels, ", ")
	pattern, invite, guild := cfg.Regex, cfg.InviteURL, cfg.GuildID
	changed := false
	for key, value := range values {
		switch key {
		case "playground_setting.studio_discord_gate_models":
			models = value
		case "playground_setting.studio_discord_gate_regex":
			pattern = value
		case "playground_setting.studio_discord_gate_invite_url":
			invite = value
		case "playground_setting.studio_discord_gate_guild_id":
			guild = value
		default:
			continue
		}
		changed = true
	}
	if !changed {
		return nil
	}
	return cfg.Validate(ctx, models, pattern, invite, guild)
}

// Clients ask for a specific model so regex semantics stay on the server.
// Preserve the existing response for Studio clients without a model query.
func GetStudioDiscordGateStatus(c *gin.Context) {
	cfg := discordbot.CurrentModelGate()
	uid := c.GetInt("id")
	active := cfg.Active
	var status discordbot.Membership
	if name, ok := c.GetQuery("model"); ok {
		gated := cfg.IsModelGated(name)
		if !gated && cfg.Active && name != "" {
			if alias, found := model.ResolveUserModelAliasFull(uid, name); found && alias != nil {
				gated = cfg.IsModelGated(alias.TargetModel)
			}
		}
		cfg.GatedModels = []string{}
		if gated {
			cfg.GatedModels = []string{name}
		}
		active = gated
	}
	if active {
		status = cfg.Membership(c.Request.Context(), uid)
	}
	cfg.Active = active
	c.Header("Cache-Control", "no-store")
	c.JSON(http.StatusOK, gin.H{"success": true, "data": struct {
		discordbot.ModelGate
		discordbot.Membership
		RetryAfter int64 `json:"retry_after,omitempty"`
	}{cfg, status, discordbot.GateRetryAfter()}})
}

func enforceStudioDiscordGate(c *gin.Context, modelName string) bool {
	return middleware.ModelAccessAllowed(c, modelName, true)
}
