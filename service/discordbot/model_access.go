package discordbot

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/service"
	"github.com/QuantumNous/new-api/setting/operation_setting"
	"github.com/QuantumNous/new-api/setting/system_setting"
)

// The original Studio keys are shared by all entry points. Active describes
// verifier readiness, not whether a configured restriction must be applied.
type ModelGate struct {
	BotEnabled         bool     `json:"bot_enabled"`
	OAuthEnabled       bool     `json:"oauth_enabled"`
	PrerequisitesReady bool     `json:"prerequisites_ready"`
	Active             bool     `json:"active"`
	GatedModels        []string `json:"gated_models"`
	InviteURL          string   `json:"invite_url"`
	GuildID            string   `json:"guild_id"`
	DiscordClientID    string   `json:"discord_client_id"`
	BotToken           string   `json:"-"`
	Regex              string   `json:"-"`
	pattern            *regexp.Regexp
	invalid            bool
}

func CurrentModelGate() ModelGate {
	common.OptionMapRWMutex.RLock()
	pg := operation_setting.GetPlaygroundSetting()
	oauth := system_setting.GetDiscordSettings()
	value := func(field, key string) string {
		if field == "" {
			field = common.OptionMap["playground_setting.studio_discord_gate_"+key]
		}
		return strings.TrimSpace(field)
	}
	raw := value(pg.StudioDiscordGateModels, "models")
	cfg := ModelGate{
		Regex:           value(pg.StudioDiscordGateRegex, "regex"),
		GuildID:         value(pg.StudioDiscordGateGuildID, "guild_id"),
		InviteURL:       value(pg.StudioDiscordGateInviteURL, "invite_url"),
		DiscordClientID: strings.TrimSpace(oauth.ClientId),
		BotToken:        model.DiscordBotToken(common.OptionMap),
	}
	cfg.BotEnabled = common.OptionMap["discord_bot.enabled"] == "true" && cfg.BotToken != ""
	cfg.OAuthEnabled = oauth.Enabled && cfg.DiscordClientID != ""
	common.OptionMapRWMutex.RUnlock()
	cfg.PrerequisitesReady = cfg.BotEnabled && cfg.OAuthEnabled
	seen := map[string]bool{}
	for _, name := range strings.Split(raw, ",") {
		name = strings.TrimSpace(name)
		key := strings.ToLower(name)
		if key != "" && !seen[key] {
			seen[key] = true
			cfg.GatedModels = append(cfg.GatedModels, name)
		}
	}
	var err error
	cfg.pattern, err = operation_setting.CompileModelAccessRegex(cfg.Regex)
	cfg.invalid = err != nil
	if cfg.InviteURL != "" && inviteCode(cfg.InviteURL) == "" {
		cfg.InviteURL = ""
	}
	cfg.Active = !cfg.invalid && cfg.PrerequisitesReady && cfg.GuildID != "" && (len(cfg.GatedModels) > 0 || cfg.pattern != nil)
	return cfg
}

func (g ModelGate) IsModelGated(name string) bool {
	name = strings.TrimSpace(name)
	if name == "" || (len(g.GatedModels) == 0 && g.Regex == "") {
		return false
	}
	base := service.ParseModelTags(name).Base
	for _, id := range g.GatedModels {
		if strings.EqualFold(id, name) || strings.EqualFold(id, base) {
			return true
		}
	}
	return g.invalid || g.pattern != nil && (g.pattern.MatchString(name) || base != name && g.pattern.MatchString(base))
}

var (
	guildIDPattern = regexp.MustCompile(`^[0-9]{17,20}$`)
	invitePattern  = regexp.MustCompile(`^[A-Za-z0-9-]{2,32}$`)
	gateSlots      = make(chan struct{}, 8)
)

func inviteCode(link string) string {
	u, err := url.Parse(strings.TrimSpace(link))
	if err != nil || u.Scheme != "https" || u.User != nil || u.Port() != "" {
		return ""
	}
	path := strings.Trim(u.Path, "/")
	switch strings.TrimPrefix(strings.ToLower(u.Hostname()), "www.") {
	case "discord.gg":
	case "discord.com", "discordapp.com":
		if !strings.HasPrefix(path, "invite/") {
			return ""
		}
		path = strings.TrimPrefix(path, "invite/")
	default:
		return ""
	}
	if !invitePattern.MatchString(path) {
		return ""
	}
	return path
}

// All membership and settings requests use the bot's existing REST cooldown.
func (g ModelGate) get(ctx context.Context, path string, out any) (int, error) {
	select {
	case gateSlots <- struct{}{}:
		defer func() { <-gateSlots }()
	default:
		return 0, errors.New("Discord verification is busy")
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "https://discord.com/api/v10/"+path, nil)
	if err != nil {
		return 0, err
	}
	req.Header.Set("Authorization", "Bot "+g.BotToken)
	req.Header.Set("User-Agent", "BetterNewAPI-StudioGate/1.0")
	client := http.Client{Timeout: 5 * time.Second, Transport: discordREST{base: http.DefaultTransport, pause: &discordPause}, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	resp, err := client.Do(req)
	if err != nil {
		return 0, errors.New("Discord verification unavailable")
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return resp.StatusCode, fmt.Errorf("Discord verification failed (HTTP %d)", resp.StatusCode)
	}
	const limit = 1 << 20
	body, err := io.ReadAll(io.LimitReader(resp.Body, limit+1))
	if err != nil || len(body) > limit || common.Unmarshal(body, out) != nil {
		return 0, errors.New("invalid Discord verification response")
	}
	return resp.StatusCode, nil
}

func (g ModelGate) Validate(ctx context.Context, models, pattern, invite, guild string) error {
	if _, err := operation_setting.CompileModelAccessRegex(pattern); err != nil {
		return err
	}
	if strings.Trim(models, ", \t\n\r") == "" && strings.TrimSpace(pattern) == "" {
		return nil
	}
	if !g.PrerequisitesReady {
		return errors.New("Discord Bot and Discord Login Required")
	}
	guild = strings.TrimSpace(guild)
	if !guildIDPattern.MatchString(guild) {
		return errors.New("invalid Discord Server ID (expected 17-20 digits)")
	}
	code := inviteCode(invite)
	if code == "" {
		return errors.New("invalid Discord invite URL")
	}
	var server struct {
		ID string `json:"id"`
	}
	if _, err := g.get(ctx, "guilds/"+guild, &server); err != nil {
		return err
	}
	if server.ID != guild {
		return errors.New("Discord Server ID could not be verified")
	}
	var result struct {
		Guild struct {
			ID string `json:"id"`
		} `json:"guild"`
	}
	if _, err := g.get(ctx, "invites/"+code, &result); err != nil {
		return err
	}
	if result.Guild.ID != guild {
		return errors.New("Discord invite does not match the configured server")
	}
	return nil
}

func (g ModelGate) checkMember(ctx context.Context, id string) (bool, error) {
	var member struct {
		User struct {
			ID string `json:"id"`
		} `json:"user"`
		Pending bool `json:"pending"`
	}
	status, err := g.get(ctx, "guilds/"+url.PathEscape(g.GuildID)+"/members/"+url.PathEscape(id), &member)
	if status == http.StatusNotFound {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	if member.User.ID != id {
		return false, errors.New("Discord member ID could not be verified")
	}
	return !member.Pending, nil
}

type Membership struct {
	Linked     bool   `json:"discord_linked"`
	Member     bool   `json:"in_server"`
	CheckError string `json:"check_error"`
}

func (g ModelGate) Membership(ctx context.Context, uid int) Membership {
	const unavailable = "DISCORD_GATE_UNAVAILABLE"
	if !g.Active || uid <= 0 {
		return Membership{CheckError: unavailable}
	}
	u, err := model.GetUserById(uid, false)
	if err != nil || u == nil {
		return Membership{CheckError: unavailable}
	}
	id := strings.TrimSpace(u.DiscordId)
	if id == "" {
		return Membership{}
	}
	member, err := g.checkMember(ctx, id)
	if err != nil {
		return Membership{Linked: true, CheckError: unavailable}
	}
	return Membership{Linked: true, Member: member}
}

func GateRetryAfter() int64 {
	if left := time.Until(discordPause.deadline()); left > 0 {
		return int64((left-1)/time.Second) + 1
	}
	return 0
}
