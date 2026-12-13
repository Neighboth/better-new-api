package model

import (
	"errors"
	"strconv"
	"strings"
	"time"

	"github.com/QuantumNous/new-api/common"
	"gorm.io/gorm"
)

var ErrDiscordAlreadyBound = errors.New("Discord account already bound")

func ValidDiscordID(id string) bool {
	n, err := strconv.ParseUint(id, 10, 64)
	return err == nil && n != 0 && strconv.FormatUint(n, 10) == id
}

func DiscordLinkEnabled() bool {
	var flags []Option
	err := DB.Where(map[string]any{"key": []string{"discord.enabled", "discord_bot.enabled"}}).Find(&flags).Error
	return err == nil && len(flags) == 2 && flags[0].Value == "true" && flags[1].Value == "true"
}

// Discord IDs are indexed, but not unique (many unbound users have an empty
// string). Serialize OAuth signup, profile binding and settings changes on the
// same persistent row. Use a current read even on MySQL REPEATABLE READ.
func CheckDiscordClaim(tx *gorm.DB, id string, fromBot bool) error {
	if !ValidDiscordID(id) {
		return ErrAuthFlowInvalid
	}
	flag := Option{Key: "discord.enabled"}
	if err := lockForUpdate(tx).First(&flag).Error; err != nil || flag.Value != "true" {
		return ErrAuthFlowInvalid
	}
	if fromBot {
		bot := Option{Key: "discord_bot.enabled"}
		if err := lockForUpdate(tx).First(&bot).Error; err != nil || bot.Value != "true" {
			return ErrAuthFlowInvalid
		}
	}
	var owners []User
	if err := lockForUpdate(tx).Unscoped().Select("id").Where("discord_id = ?", id).Limit(1).Find(&owners).Error; err != nil {
		return err
	}
	if len(owners) != 0 {
		return ErrDiscordAlreadyBound
	}
	return nil
}

// Recheck the live session after network I/O, immediately before committing.
func BindDiscordAccount(flow *AuthFlow, id, username string, fromBot bool) error {
	return DB.Transaction(func(tx *gorm.DB) error {
		if err := CheckDiscordClaim(tx, id, fromBot); err != nil {
			return err
		}
		var session UserSession
		if err := lockForUpdate(tx).Where("sid = ? AND user_id = ?", flow.SessionId, flow.UserId).First(&session).Error; err != nil {
			return ErrAuthFlowInvalid
		}
		now := time.Now()
		if !flow.ExpiresAt.After(now) || session.Status != UserSessionStatusActive || session.RevokedAt != 0 || session.ExpiresAt <= now.Unix() {
			return ErrAuthFlowInvalid
		}
		result := tx.Model(&User{}).Where("id = ? AND status = ? AND auth_version = ?", flow.UserId, common.UserStatusEnabled, session.UserAuthVersion).
			Where("discord_id IS NULL OR discord_id = ?", "").
			Updates(map[string]any{"discord_id": id, "discord_username": strings.TrimSpace(username)})
		if result.Error != nil {
			return result.Error
		}
		if result.RowsAffected != 1 {
			return ErrDiscordAlreadyBound
		}
		return nil
	})
}
