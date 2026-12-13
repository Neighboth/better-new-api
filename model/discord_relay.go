package model

import (
	"errors"
	"strings"

	"github.com/QuantumNous/new-api/common"
)

var errDiscordRelayIdentity = errors.New("a dedicated Discord relay key is required")

// A binding alone is not consent to bill an arbitrary personal API key. The
// token name ties the opt-in to this Discord ID even after unlinking/rebinding.
func DiscordLinkedRelayToken(discordID string) (*Token, error) {
	if discordID == "" {
		return nil, errDiscordRelayIdentity
	}
	var users []User
	if err := DB.Select("id", "status").Where("discord_id = ?", discordID).Limit(2).Find(&users).Error; err != nil || len(users) != 1 || users[0].Status != common.UserStatusEnabled {
		return nil, errDiscordRelayIdentity
	}
	name := "discord-bot:" + discordID
	var tokens []Token
	if err := DB.Where("user_id = ? AND name = ? AND status = ?", users[0].Id, name, common.TokenStatusEnabled).Limit(2).Find(&tokens).Error; err != nil || len(tokens) != 1 || tokens[0].Name != name {
		return nil, errDiscordRelayIdentity
	}
	return &tokens[0], nil
}

// Shared use requires an operator-provisioned, quota-limited service key.
func DiscordSharedRelayToken(key string) (*Token, error) {
	if strings.TrimSpace(key) == "" {
		return nil, errDiscordRelayIdentity
	}
	var token Token
	result := DB.Where(&Token{Key: key, Name: "discord-bot", Status: common.TokenStatusEnabled}).Limit(1).Find(&token)
	if result.Error != nil || result.RowsAffected != 1 || token.Key != key || token.Name != "discord-bot" || token.UnlimitedQuota || token.UserId <= 0 {
		return nil, errDiscordRelayIdentity
	}
	var owner User
	if err := DB.Select("id", "status", "role").First(&owner, token.UserId).Error; err != nil || owner.Role != common.RoleCommonUser || owner.Status != common.UserStatusEnabled {
		return nil, errDiscordRelayIdentity
	}
	return &token, nil
}
