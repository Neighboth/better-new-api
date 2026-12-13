package model

import (
	"errors"
	"strings"
	"sync"

	"github.com/QuantumNous/new-api/common"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// Keep a periodic read from publishing an older snapshot over a completed save.
var discordOptionsMu sync.Mutex

func IsDiscordOption(key string) bool {
	return strings.HasPrefix(key, "discord_bot.") || strings.HasPrefix(key, "discord.")
}

func IsModelAccessOption(key string) bool {
	return strings.HasPrefix(key, "playground_setting.studio_discord_gate_")
}

// A switch from IDs to a regex (or to another guild) must be visible as one
// change. Do not publish the cleared old selector before its replacement.
func publishModelAccess(rows []*Option) {
	common.OptionMapRWMutex.Lock()
	defer common.OptionMapRWMutex.Unlock()
	for _, row := range rows {
		if IsModelAccessOption(row.Key) {
			common.OptionMap[row.Key] = row.Value
			handleConfigUpdate(row.Key, row.Value)
		}
	}
}

func DiscordBotToken(options map[string]string) string {
	token, ok := options["discord_bot.token"]
	if !ok {
		token = options["discord_bot.bot_token"]
	}
	return strings.TrimSpace(token)
}

// All writers serialize on the OAuth flag, even on a first install. Read the
// committed prerequisites in this transaction rather than validating a cache.
func saveDiscordOptions(tx *gorm.DB, changes map[string]string) ([]*Option, error) {
	anchor := Option{Key: "discord.enabled", Value: "false"}
	if err := tx.Clauses(clause.OnConflict{DoNothing: true}).Create(&anchor).Error; err != nil {
		return nil, err
	}
	if err := lockForUpdate(tx).First(&anchor).Error; err != nil {
		return nil, err
	}
	var rows []*Option
	if err := tx.Where(clause.Like{Column: clause.Column{Name: "key"}, Value: "discord%"}).Find(&rows).Error; err != nil {
		return nil, err
	}
	state := make(map[string]string)
	for _, row := range rows {
		if IsDiscordOption(row.Key) {
			state[row.Key] = row.Value
		}
	}
	previouslyEnabled := state["discord.enabled"] == "true"
	writes := make(map[string]string)
	for key, value := range changes {
		if !IsDiscordOption(key) {
			continue
		}
		switch key {
		case "discord.enabled", "discord_bot.enabled":
			if value != "true" && value != "false" {
				return nil, errors.New("invalid Discord switch")
			}
		case "discord_bot.token_configured":
			return nil, errors.New("read-only Discord setting")
		case "discord.client_id", "discord.client_secret", "discord_bot.token", "discord_bot.bot_token":
			value = strings.TrimSpace(value)
		}
		writes[key], state[key] = value, value
	}
	oauth := state["discord.enabled"] == "true"
	if oauth && (strings.TrimSpace(state["discord.client_id"]) == "" || strings.TrimSpace(state["discord.client_secret"]) == "") {
		return nil, errors.New("Discord OAuth requires a client ID and secret")
	}
	if !oauth && writes["discord_bot.enabled"] == "true" {
		return nil, errors.New("enable Discord OAuth before enabling the bot")
	}
	// A stale bot flag must not start the bot when login is re-enabled.
	if !oauth || (!previouslyEnabled && writes["discord_bot.enabled"] != "true") {
		writes["discord_bot.enabled"], state["discord_bot.enabled"] = "false", "false"
	}
	if state["discord_bot.enabled"] == "true" && DiscordBotToken(state) == "" {
		return nil, errors.New("Discord bot token required")
	}
	for key, value := range writes {
		if err := tx.Save(&Option{Key: key, Value: value}).Error; err != nil {
			return nil, err
		}
	}
	rows = nil
	for key, value := range state {
		rows = append(rows, &Option{Key: key, Value: value})
	}
	return rows, nil
}

func publishDiscordOptions(rows []*Option) {
	common.OptionMapRWMutex.Lock()
	defer common.OptionMapRWMutex.Unlock()
	for key := range common.OptionMap {
		if IsDiscordOption(key) {
			delete(common.OptionMap, key)
		}
	}
	common.OptionMap["discord.enabled"] = "false"
	common.OptionMap["discord.client_id"] = ""
	common.OptionMap["discord.client_secret"] = ""
	for _, row := range rows {
		if !IsDiscordOption(row.Key) {
			continue
		}
		common.OptionMap[row.Key] = row.Value
	}
	for _, key := range []string{"discord.client_id", "discord.client_secret", "discord.enabled"} {
		handleConfigUpdate(key, common.OptionMap[key])
	}
}
