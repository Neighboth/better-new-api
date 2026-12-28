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

type localRelay struct {
	ctx       context.Context
	discordID string
	tokenID   int
	accountID int
}

func (b *Bot) relayFor(discordID string, settings Settings) (*localRelay, error) {
	if _, err := strconv.ParseUint(discordID, 10, 64); err != nil || !settings.Enabled {
		return nil, errors.New("Discord relay unavailable")
	}
	client := &localRelay{ctx: b.ctx, discordID: discordID}
	token, err := client.identity()
	if err != nil {
		return nil, err
	}
	client.tokenID, client.accountID = token.Id, token.UserId
	return client, nil
}

// Recheck revocation and ownership for every tool turn and task read. A
// different token must never take over an existing task, even after relinking.
// Linked accounts are billed directly (wallet or subscription) through an
// automatic hidden token; no user-created API key and no administrator ENV key
// is required.
func (l *localRelay) identity() (*model.Token, error) {
	settings := currentSettings()
	if l.ctx.Err() != nil || !settings.Enabled {
		return nil, errors.New("Discord relay disabled or settings changed")
	}
	token, err := model.DiscordLinkedRelayToken(l.discordID)
	if err != nil {
		if settings.OnlyLinkedAccounts {
			return nil, errors.New("Link your site account with /link to use AI features.")
		}
		// Optional legacy shared key: used only when the administrator set it
		// up; otherwise an unlinked Discord user must link an account.
		token, err = model.DiscordSharedRelayToken(strings.TrimPrefix(strings.TrimSpace(os.Getenv("DISCORD_RELAY_API_KEY")), "sk-"))
		if err != nil {
			return nil, errors.New("Link your site account with /link to use AI features.")
		}
	}
	if token.Key == "" || strings.ContainsAny(token.Key, "- \t\r\n") || token.Id <= 0 || (token.ExpiredTime != -1 && token.ExpiredTime <= common.GetTimestamp()) || (l.tokenID != 0 && (l.tokenID != token.Id || l.accountID != token.UserId)) {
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
		return nil, "", fmt.Errorf("relay returned HTTP %d", resp.StatusCode)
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
