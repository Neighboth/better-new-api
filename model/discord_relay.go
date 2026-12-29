package model

import (
	"errors"
	"strings"

	"github.com/QuantumNous/new-api/common"
	"gorm.io/gorm"
)

var errDiscordRelayIdentity = errors.New("a dedicated Discord relay key is required")

// DiscordLinkedRelayToken returns the hidden relay token of the site account
// linked to this Discord user. The account is billed directly (wallet or
// subscription), so the user never has to create an API key by hand and no
// administrator-provided shared key is required. The token is created on
// first use and hidden from the user's token list.
func DiscordLinkedRelayToken(discordID string) (*Token, error) {
	if !ValidDiscordID(discordID) {
		return nil, errDiscordRelayIdentity
	}
	var user User
	if err := DB.Where("discord_id = ?", discordID).Limit(1).Find(&user).Error; err != nil || user.Id <= 0 || user.Status != common.UserStatusEnabled {
		return nil, errDiscordRelayIdentity
	}
	name := "discord-bot:" + discordID
	var tokens []Token
	if err := DB.Where("user_id = ? AND name = ? AND status = ?", user.Id, name, common.TokenStatusEnabled).Limit(2).Find(&tokens).Error; err != nil || len(tokens) > 1 {
		return nil, errDiscordRelayIdentity
	}
	if len(tokens) == 1 {
		if tokens[0].Key == "" || strings.ContainsAny(tokens[0].Key, "- \t\r\n") {
			return nil, errDiscordRelayIdentity
		}
		return &tokens[0], nil
	}
	key, err := common.GenerateKey()
	if err != nil || key == "" {
		return nil, errDiscordRelayIdentity
	}
	now := common.GetTimestamp()
	token := Token{
		UserId:         user.Id,
		Key:            key,
		Status:         common.TokenStatusEnabled,
		Name:           name,
		CreatedTime:    now,
		AccessedTime:   now,
		ExpiredTime:    -1,
		UnlimitedQuota: true,
		Group:          user.Group,
	}
	if err := DB.Create(&token).Error; err != nil {
		// A concurrent request may have created the row before this insert.
		var existing []Token
		if DB.Where("user_id = ? AND name = ? AND status = ?", user.Id, name, common.TokenStatusEnabled).Limit(2).Find(&existing).Error != nil || len(existing) != 1 {
			return nil, errDiscordRelayIdentity
		}
		return &existing[0], nil
	}
	return &token, nil
}

// Shared use requires an operator-provisioned, quota-limited service key.
func DiscordSharedRelayToken(key string) (*Token, error) {
	key = strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(key), "sk-"))
	if key == "" {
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

// DiscordSharedServiceRelayToken resolves the shared identity used when the
// "only linked accounts" switch is off, so linked users are not charged for
// bot generations. It first reuses an operator-provisioned "discord-bot" key
// and otherwise provisions one hidden unlimited token ("discord-bot:shared",
// hidden from user token lists) owned by a site administrator. That shared
// identity funds unlinked users out of the box.
func DiscordSharedServiceRelayToken() (*Token, error) {
	var candidates []Token
	result := DB.Where("name = ? AND status = ?", "discord-bot", common.TokenStatusEnabled).Limit(1).Find(&candidates)
	if result.Error == nil && len(candidates) == 1 {
		if token, err := DiscordSharedRelayToken(candidates[0].Key); err == nil {
			return token, nil
		}
	}
	if token := findHiddenSharedToken(); token != nil {
		return token, nil
	}
	var owner User
	if err := DB.Where("role = ? AND status = ?", common.RoleRootUser, common.UserStatusEnabled).Order("id asc").First(&owner).Error; err != nil {
		if err := DB.Where("role >= ? AND status = ?", common.RoleAdminUser, common.UserStatusEnabled).Order("role desc").Order("id asc").First(&owner).Error; err != nil || owner.Id <= 0 {
			return nil, errDiscordRelayIdentity
		}
	}
	key, err := common.GenerateKey()
	if err != nil || key == "" {
		return nil, errDiscordRelayIdentity
	}
	group := strings.TrimSpace(owner.Group)
	if group == "" {
		group = "default"
	}
	now := common.GetTimestamp()
	token := Token{
		UserId:         owner.Id,
		Key:            key,
		Status:         common.TokenStatusEnabled,
		Name:           "discord-bot:shared",
		CreatedTime:    now,
		AccessedTime:   now,
		ExpiredTime:    -1,
		UnlimitedQuota: true,
		Group:          group,
	}
	if err := DB.Create(&token).Error; err != nil {
		if existing := findHiddenSharedToken(); existing != nil {
			return existing, nil
		}
		return nil, errDiscordRelayIdentity
	}
	return &token, nil
}

func findHiddenSharedToken() *Token {
	var tokens []Token
	if err := DB.Where("name = ? AND status = ?", "discord-bot:shared", common.TokenStatusEnabled).Limit(1).Find(&tokens).Error; err != nil || len(tokens) != 1 {
		return nil
	}
	token := tokens[0]
	if token.Key == "" || strings.ContainsAny(token.Key, "- \t\r\n") || token.UserId <= 0 {
		return nil
	}
	var owner User
	if err := DB.Select("id", "status").First(&owner, token.UserId).Error; err != nil || owner.Status != common.UserStatusEnabled {
		return nil
	}
	return &token
}

// BindDiscordByLinkCode binds a Discord identity to the authenticated site
// user using the one-time code from the /link command. The code itself proves
// control of the Discord account, so no second OAuth round-trip is required;
// later OAuth logins reuse the same discord_id.
func BindDiscordByLinkCode(userID int, code string) (string, error) {
	if userID <= 0 || len(strings.TrimSpace(code)) != 43 {
		return "", ErrAuthFlowInvalid
	}
	match := AuthFlowMatch{Purpose: AuthFlowPurposeDiscordLink, Provider: "discord", Intent: AuthFlowIntentBind}
	flow, err := ConsumeAuthFlow(strings.TrimSpace(code), match)
	if err != nil {
		return "", err
	}
	discordID := strings.TrimSpace(flow.Payload)
	if !ValidDiscordID(discordID) {
		return "", ErrAuthFlowInvalid
	}
	err = DB.Transaction(func(tx *gorm.DB) error {
		if err := CheckDiscordClaim(tx, discordID, true); err != nil {
			return err
		}
		var current User
		if err := lockForUpdate(tx).Select("id", "status").First(&current, userID).Error; err != nil || current.Status != common.UserStatusEnabled {
			return ErrAuthFlowInvalid
		}
		result := tx.Model(&User{}).Where("id = ? AND status = ?", userID, common.UserStatusEnabled).
			Where("discord_id IS NULL OR discord_id = ?", "").
			Update("discord_id", discordID)
		if result.Error != nil {
			return result.Error
		}
		if result.RowsAffected != 1 {
			return ErrDiscordAlreadyBound
		}
		return nil
	})
	if err != nil {
		return "", err
	}
	return discordID, nil
}
