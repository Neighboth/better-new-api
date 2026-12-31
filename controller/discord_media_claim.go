package controller

import (
	"net/http"
	"strings"

	"github.com/QuantumNous/new-api/model"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	"github.com/gin-gonic/gin"
)

const discordMediaIDContextKey = "discord_media_id"

// applyDiscordMediaClaim consumes the backend-created Discord provenance
// claim only after normal token authentication. The claim can never change
// owner, billing account, kind or the preallocated public task ID.
func applyDiscordMediaClaim(c *gin.Context, info *relaycommon.RelayInfo, kind string) bool {
	claim := strings.TrimSpace(c.GetHeader(model.DiscordMediaRelayHeader))
	if claim == "" {
		return true
	}
	media, err := model.ClaimDiscordMedia(claim, c.GetInt("token_id"), c.GetInt("id"), kind)
	if err != nil || media == nil {
		c.JSON(http.StatusForbidden, gin.H{
			"error": gin.H{
				"message": "Discord media authorization is invalid or expired.",
				"type":    "invalid_request_error",
				"code":    "discord_media_claim_invalid",
			},
		})
		return false
	}
	c.Set(discordMediaIDContextKey, media.ID)
	if kind == "video" && info != nil && info.TaskRelayInfo != nil && media.TaskID != "" {
		info.TaskRelayInfo.PublicTaskID = media.TaskID
	}
	return true
}
