package service

import (
	"context"
	"errors"
	"io"
	"maps"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/setting/operation_setting"
)

const exchangeRateCacheTTL = 1 * time.Minute

type exchangeRateCache struct {
	mu         sync.Mutex
	rates      map[string]float64
	fetchedAt  time.Time
	refreshing bool
	retryAt    time.Time
}

var globalExchangeRates = &exchangeRateCache{
	rates: map[string]float64{"USD": 1},
}

// GetExchangeRates returns cached USD-based exchange rates (1 USD = rate[CODE]).
// Falls back to stale cache if live API calls fail.
func GetExchangeRates(ctx context.Context, forceRefresh bool) (map[string]float64, error) {
	cache := globalExchangeRates
	cache.mu.Lock()
	now := time.Now()
	// Published rate maps are immutable. Never wait behind another status
	// request's network call, or let a manual refresh bypass a cooldown.
	previous := cache.rates
	switch {
	case !forceRefresh && len(previous) > 1 && now.Sub(cache.fetchedAt) < exchangeRateCacheTTL:
		cache.mu.Unlock()
		return maps.Clone(previous), nil
	case cache.retryAt.After(now):
		limited := webRateLimit(cache.retryAt, now)
		cache.mu.Unlock()
		return maps.Clone(previous), limited
	case cache.refreshing:
		cache.mu.Unlock()
		if forceRefresh || len(previous) <= 1 {
			return maps.Clone(previous), ErrWebRequestCapacity
		}
		return maps.Clone(previous), nil
	}
	cache.refreshing = true
	cache.mu.Unlock()

	ctx, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()
	rates, err := fetchLiveUSDExchangeRates(ctx)
	cache.mu.Lock()
	cache.refreshing = false
	var limited *WebRateLimitError
	if err == nil {
		cache.rates = rates
		cache.fetchedAt = time.Now()
	} else if errors.As(err, &limited) {
		cache.retryAt = limited.observedDeadline
		if cache.retryAt.IsZero() {
			cache.retryAt = time.Now().Add(time.Duration(min(limited.Seconds, int64((1<<63-1)/time.Second))) * time.Second)
		}
	}
	result := cache.rates
	cache.mu.Unlock()
	return maps.Clone(result), err
}

func fetchLiveUSDExchangeRates(ctx context.Context) (map[string]float64, error) {
	for _, endpoint := range []string{
		"https://cdn.jsdelivr.net/npm/@fawazahmed0/currency-api@latest/v1/currencies/usd.json",
		"https://open.er-api.com/v6/latest/USD",
	} {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
		if err != nil {
			return nil, err
		}
		resp, err := DoProviderRequest(&http.Client{Timeout: 8 * time.Second}, req)
		var limited *WebRateLimitError
		if errors.As(err, &limited) || errors.Is(err, ErrWebRequestCapacity) {
			return nil, err
		}
		if err != nil {
			continue
		}
		if rates := decodeUSDRates(resp); len(rates) > 1 {
			return rates, nil
		}
	}
	return nil, errors.New("failed to fetch USD exchange rates from live providers")
}

func decodeUSDRates(resp *http.Response) map[string]float64 {
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil
	}
	var payload struct {
		USD   map[string]float64 `json:"usd"`
		Rates map[string]float64 `json:"rates"`
	}
	const limit = 256 << 10
	data, err := io.ReadAll(io.LimitReader(resp.Body, limit+1))
	if err != nil || len(data) > limit || common.Unmarshal(data, &payload) != nil {
		return nil
	}
	if payload.USD != nil {
		payload.Rates = payload.USD
	}
	rates := map[string]float64{"USD": 1}
	for k, v := range payload.Rates {
		if v > 0 {
			rates[strings.ToUpper(strings.TrimSpace(k))] = v
		}
	}
	return rates
}

// ResolveDisplayCurrencies returns the configured display currencies with live
// exchange rates populated for any currency configured with AutoRate or rate <= 0.
func ResolveDisplayCurrencies(ctx context.Context, configured []operation_setting.DisplayCurrencyOption, autoRates bool) []operation_setting.DisplayCurrencyOption {
	if len(configured) == 0 {
		return nil
	}

	var liveRates map[string]float64
	needsLive := autoRates
	if !needsLive {
		for _, c := range configured {
			if c.AutoRate || (c.ExchangeRate <= 0 && !strings.EqualFold(c.Code, "TOKENS")) {
				needsLive = true
				break
			}
		}
	}
	if needsLive {
		liveRates, _ = GetExchangeRates(ctx, false)
	}

	out := make([]operation_setting.DisplayCurrencyOption, 0, len(configured))
	for _, c := range configured {
		code := strings.ToUpper(strings.TrimSpace(c.Code))
		if code == "" {
			continue
		}
		item := c
		item.Code = code
		if code == "USD" {
			item.ExchangeRate = 1
			if item.Symbol == "" {
				item.Symbol = "$"
			}
		} else if code == "TOKENS" {
			item.ExchangeRate = 1
		} else if (c.AutoRate || autoRates || c.ExchangeRate <= 0) && liveRates != nil {
			if r, ok := liveRates[code]; ok && r > 0 {
				item.ExchangeRate = r
			}
		}
		out = append(out, item)
	}
	return out
}
