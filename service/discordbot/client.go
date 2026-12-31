package discordbot

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
)

const localRelayMaxBody = 16 << 20
const localRelayMaxMediaBody = 24 << 20

var relayPause retryPause
var relayCapacity = make(chan struct{}, 8)
var relayHTTP = &http.Client{Timeout: 120 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}

// errLinkRequired is returned when the bot needs a linked site account. The
// message is replaced by the localized link prompt before reaching users.
var errLinkRequired = errors.New("Discord account link required")

type localRelay struct {
	ctx           context.Context
	discordID     string
	tokenID       int
	accountID     int
	billingUserID int
	mediaClaim    string
	// shared marks the "only linked accounts" switch as off: the shared bot
	// identity runs the request so linked users are not billed.
	shared bool
	// linked marks a relay authenticated by the user's own hidden token.
	linked bool
}

func (b *Bot) relayFor(discordID string, settings Settings) (*localRelay, error) {
	if _, err := strconv.ParseUint(discordID, 10, 64); err != nil || !settings.Enabled {
		return nil, errors.New("Discord relay unavailable")
	}
	client := &localRelay{ctx: b.ctx, discordID: discordID}
	if settings.OnlyLinkedAccounts {
		token, err := model.DiscordLinkedRelayToken(discordID)
		if err != nil {
			return nil, errLinkRequired
		}
		client.tokenID, client.accountID, client.billingUserID = token.Id, token.UserId, token.UserId
		client.linked = true
		return client, nil
	}
	// Toggle off: account linking is not required and linked accounts must not
	// be charged, so every request runs on the shared bot identity.
	client.shared = true
	if user, userErr := findUserByDiscordID(discordID); userErr == nil && user != nil {
		client.accountID = user.Id
	}
	token, err := sharedRelayToken()
	if err != nil {
		// A shared identity could not be provisioned (no site administrator
		// exists yet): fall back to the linked account so the bot still works.
		linked, linkErr := model.DiscordLinkedRelayToken(discordID)
		if linkErr != nil {
			return nil, errLinkRequired
		}
		client.shared = false
		client.linked = true
		client.tokenID, client.accountID, client.billingUserID = linked.Id, linked.UserId, linked.UserId
		return client, nil
	}
	client.tokenID = token.Id
	client.billingUserID = token.UserId
	return client, nil
}

func sharedRelayToken() (*model.Token, error) {
	key := strings.TrimPrefix(strings.TrimSpace(os.Getenv("DISCORD_RELAY_API_KEY")), "sk-")
	if key != "" {
		if token, err := model.DiscordSharedRelayToken(key); err == nil {
			return token, nil
		}
	}
	return model.DiscordSharedServiceRelayToken()
}

// Recheck revocation and ownership for every tool turn and task read. A
// different token must never take over an existing task, even after relinking.
// Linked accounts are billed directly (wallet or subscription) through an
// automatic hidden token when only-linked mode is on; with the switch off the
// shared bot identity is used so no Discord user is charged.
func (l *localRelay) identity() (*model.Token, error) {
	settings := currentSettings()
	if l.ctx.Err() != nil || !settings.Enabled {
		return nil, errors.New("Discord relay disabled or settings changed")
	}
	var token *model.Token
	var err error
	if l.linked {
		if !settings.OnlyLinkedAccounts {
			return nil, errors.New("Discord relay settings changed")
		}
		token, err = model.DiscordLinkedRelayToken(l.discordID)
		if err != nil {
			return nil, errLinkRequired
		}
		if l.accountID != 0 && token.UserId != l.accountID {
			return nil, errors.New("Discord relay key unavailable")
		}
	} else {
		if settings.OnlyLinkedAccounts {
			return nil, errors.New("Discord relay settings changed")
		}
		token, err = model.GetTokenById(l.tokenID)
		if err != nil || token == nil || token.Status != common.TokenStatusEnabled {
			return nil, errors.New("Discord relay key unavailable")
		}
	}
	if token.Key == "" || strings.ContainsAny(token.Key, "- \t\r\n") || token.Id <= 0 || (token.ExpiredTime != -1 && token.ExpiredTime <= common.GetTimestamp()) || (l.tokenID != 0 && l.tokenID != token.Id) {
		return nil, errors.New("Discord relay key unavailable")
	}
	return token, nil
}

func (l *localRelay) request(path string, payload any, output any) ([]byte, string, error) {
	select {
	case relayCapacity <- struct{}{}:
		defer func() { <-relayCapacity }()
	default:
		return nil, "", errors.New("Discord relay is busy")
	}
	if until := relayPause.deadline(); until.After(time.Now()) {
		return nil, "", fmt.Errorf("relay rate limited (429); retry after %d s", int64(time.Until(until)/time.Second)+1)
	}
	token, err := l.identity()
	if err != nil {
		return nil, "", err
	}
	port := os.Getenv("PORT")
	if port == "" && common.Port != nil {
		port = strconv.Itoa(*common.Port)
	}
	if port == "" {
		port = "3000"
	}
	if n, err := strconv.ParseUint(port, 10, 16); err != nil || n == 0 {
		return nil, "", errors.New("invalid relay port")
	}
	var body io.Reader
	method := http.MethodGet
	if payload != nil {
		raw, err := common.Marshal(payload)
		if err != nil {
			return nil, "", errors.New("invalid relay request")
		}
		body = bytes.NewReader(raw)
		method = http.MethodPost
	}
	req, err := http.NewRequestWithContext(l.ctx, method, "http://127.0.0.1:"+port+path, body)
	if err != nil {
		return nil, "", errors.New("invalid relay endpoint")
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	req.Header.Set("Authorization", "Bearer sk-"+token.Key)
	if method == http.MethodPost && (path == "/v1/images/generations" || path == "/v1/videos") && l.mediaClaim != "" {
		req.Header.Set(model.DiscordMediaRelayHeader, l.mediaClaim)
	}
	resp, err := relayHTTP.Do(req)
	if err != nil {
		return nil, "", errors.New("local relay unavailable")
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusTooManyRequests {
		// Upstream providers sometimes return day-scale Retry-After values.
		// Bound the local bot cooldown so a single 429 cannot freeze the bot
		// for hours while channels rotate and recover.
		retryAfter := strings.TrimSpace(resp.Header.Get("Retry-After"))
		if seconds, err := strconv.ParseFloat(retryAfter, 64); err == nil && seconds > 0 {
			if seconds > 600 {
				seconds = 600
			}
			relayPause.record("", seconds)
		} else {
			relayPause.record("", 60)
		}
		return nil, "", fmt.Errorf("relay rate limited (429); retry after %d s", int64(time.Until(relayPause.deadline())/time.Second)+1)
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 64<<10))
		if strings.Contains(string(body), "upstream authentication rejected") {
			return nil, "", newBotError("error.provider_auth")
		}
		return nil, "", newBotError("error.relay_status", resp.StatusCode)
	}
	limit := int64(localRelayMaxBody)
	if output == nil {
		limit = localRelayMaxMediaBody
	}
	raw, err := io.ReadAll(io.LimitReader(resp.Body, limit+1))
	if err != nil || len(raw) == 0 || int64(len(raw)) > limit {
		return nil, "", errors.New("empty or oversized relay response")
	}
	if output != nil {
		if common.Unmarshal(raw, output) != nil {
			return nil, "", errors.New("invalid relay response")
		}
		return nil, "", nil
	}
	return raw, resp.Header.Get("Content-Type"), nil
}
