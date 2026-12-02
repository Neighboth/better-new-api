package colab

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/google/uuid"
	"github.com/gorilla/websocket"
)

const (
	DefaultBaseURL       = "https://colaboratory.googleapis.com/v1beta"
	DefaultTunnelBaseURL = "https://colab.research.google.com/tun/m"
	DefaultUserInfoURL   = "https://colab.pa.googleapis.com/v1/user-info"
	DefaultTimeout       = 30 * time.Second
)

// AcceleratorSpec describes a Google Colab runtime accelerator option.
type AcceleratorSpec struct {
	ID                string `json:"id"`
	Label             string `json:"label"`
	Kind              string `json:"kind"` // cpu, gpu, tpu
	Variant           string `json:"variant"`
	Shape             string `json:"shape"`
	TunnelVariant     string `json:"-"`
	TunnelAccelerator string `json:"-"`
	HighMem           bool   `json:"-"`
	SingleShape       bool   `json:"-"`
}

// SupportedAccelerators lists the CPU, GPU, and TPU options for Google Colab.
var SupportedAccelerators = []AcceleratorSpec{
	{ID: "CPU", Label: "CPU (Standard)", Kind: "cpu", Variant: "VARIANT_UNSPECIFIED", Shape: "SHAPE_UNSPECIFIED", TunnelVariant: "", TunnelAccelerator: ""},
	{ID: "NVIDIA_TESLA_T4", Label: "GPU: NVIDIA Tesla T4 (16GB)", Kind: "gpu", Variant: "VARIANT_GPU", Shape: "SHAPE_STANDARD", TunnelVariant: "GPU", TunnelAccelerator: "T4"},
	{ID: "NVIDIA_L4", Label: "GPU: NVIDIA L4 (24GB)", Kind: "gpu", Variant: "VARIANT_GPU", Shape: "SHAPE_HIGHMEM", TunnelVariant: "GPU", TunnelAccelerator: "L4", SingleShape: true},
	{ID: "NVIDIA_TESLA_A100", Label: "GPU: NVIDIA A100 (40GB)", Kind: "gpu", Variant: "VARIANT_GPU", Shape: "SHAPE_HIGHMEM", TunnelVariant: "GPU", TunnelAccelerator: "A100", HighMem: true},
	{ID: "NVIDIA_TESLA_A100_80GB", Label: "GPU: NVIDIA A100 (80GB)", Kind: "gpu", Variant: "VARIANT_GPU", Shape: "SHAPE_HIGHMEM", TunnelVariant: "GPU", TunnelAccelerator: "A100", HighMem: true},
	{ID: "NVIDIA_RTX_PRO_6000", Label: "GPU: NVIDIA RTX PRO 6000", Kind: "gpu", Variant: "VARIANT_GPU", Shape: "SHAPE_HIGHMEM", TunnelVariant: "GPU", TunnelAccelerator: "G4", HighMem: true},
	{ID: "NVIDIA_H100_80GB", Label: "GPU: NVIDIA H100 (80GB)", Kind: "gpu", Variant: "VARIANT_GPU", Shape: "SHAPE_HIGHMEM", TunnelVariant: "GPU", TunnelAccelerator: "H100", HighMem: true},
	{ID: "TPU_V2_8", Label: "TPU: v2-8", Kind: "tpu", Variant: "VARIANT_TPU", Shape: "SHAPE_UNSPECIFIED", TunnelVariant: "TPU", TunnelAccelerator: "V28", SingleShape: true},
	{ID: "TPU_V5E_1", Label: "TPU: v5e-1", Kind: "tpu", Variant: "VARIANT_TPU", Shape: "SHAPE_UNSPECIFIED", TunnelVariant: "TPU", TunnelAccelerator: "V5E1", SingleShape: true},
	{ID: "TPU_V6E_1", Label: "TPU: v6e-1", Kind: "tpu", Variant: "VARIANT_TPU", Shape: "SHAPE_UNSPECIFIED", TunnelVariant: "TPU", TunnelAccelerator: "V6E1", SingleShape: true},
}

// LookupAccelerator resolves an accelerator ID to its spec, defaulting to T4.
func LookupAccelerator(id string) AcceleratorSpec {
	trimmed := strings.TrimSpace(id)
	for _, spec := range SupportedAccelerators {
		if strings.EqualFold(spec.ID, trimmed) {
			return spec
		}
	}
	return SupportedAccelerators[1]
}

type Client struct {
	AccessToken   string
	BaseURL       string
	TunnelBaseURL string
	UserInfoURL   string
	HTTPClient    *http.Client
}

func NewClient(accessToken string) *Client {
	return &Client{
		AccessToken:   strings.TrimSpace(accessToken),
		BaseURL:       DefaultBaseURL,
		TunnelBaseURL: DefaultTunnelBaseURL,
		UserInfoURL:   DefaultUserInfoURL,
		HTTPClient:    &http.Client{Timeout: DefaultTimeout},
	}
}

type APIError struct {
	Code    int
	Message string
}

func (e *APIError) Error() string {
	if e.Message != "" {
		return fmt.Sprintf("colab (HTTP %d): %s", e.Code, e.Message)
	}
	return fmt.Sprintf("colab: request failed with HTTP %d", e.Code)
}

func cleanColabErrorBody(code int, raw []byte) string {
	msg := strings.TrimSpace(string(raw))
	lower := strings.ToLower(msg)
	if strings.HasPrefix(lower, "<!doctype html") || strings.HasPrefix(lower, "<html") {
		if code == http.StatusBadRequest {
			return "bad request - requested accelerator or machine shape is not available for this Colab account"
		}
		return fmt.Sprintf("HTTP %d error from Google Colab", code)
	}
	if len(msg) > 400 {
		msg = msg[:400] + "..."
	}
	return msg
}

func (c *Client) do(method, path string, body any, out any) error {
	var bodyReader io.Reader
	if body != nil {
		raw, err := common.Marshal(body)
		if err != nil {
			return err
		}
		bodyReader = bytes.NewReader(raw)
	}
	req, err := http.NewRequest(method, strings.TrimRight(c.BaseURL, "/")+path, bodyReader)
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+c.AccessToken)
	req.Header.Set("Accept", "application/json")
	req.Header.Set("X-Colab-Client-Agent", "colab-cli")
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}

	resp, err := c.HTTPClient.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()

	data, err := io.ReadAll(io.LimitReader(resp.Body, 2<<20))
	if err != nil {
		return err
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return &APIError{Code: resp.StatusCode, Message: cleanColabErrorBody(resp.StatusCode, data)}
	}
	if out != nil && len(bytes.TrimSpace(data)) > 0 {
		if err := common.Unmarshal(data, out); err != nil {
			return fmt.Errorf("colab: decode response: %w", err)
		}
	}
	return nil
}

type RuntimeSpecsResponse struct {
	RuntimeSpecs []map[string]any `json:"runtimeSpecs"`
}

// ListRuntimeSpecs queries eligible runtime specs to verify OAuth token and entitlement.
func (c *Client) ListRuntimeSpecs() (*RuntimeSpecsResponse, error) {
	var out RuntimeSpecsResponse
	if err := c.do(http.MethodGet, "/runtimespecs", nil, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

func stripXSSIPrefix(raw []byte) []byte {
	trimmed := bytes.TrimSpace(raw)
	if bytes.HasPrefix(trimmed, []byte(")]}'")) {
		if idx := bytes.IndexByte(trimmed, '\n'); idx >= 0 {
			return bytes.TrimSpace(trimmed[idx+1:])
		}
		return bytes.TrimSpace(trimmed[4:])
	}
	return trimmed
}

func uuidToWebSafeBase64(u string) string {
	s := strings.ReplaceAll(strings.TrimSpace(u), "-", "_")
	for len(s) < 44 {
		s += "."
	}
	return s
}

func isTransientNetErr(err error) bool {
	if err == nil {
		return false
	}
	var apiErr *APIError
	if errors.As(err, &apiErr) {
		return apiErr.Code == http.StatusBadGateway ||
			apiErr.Code == http.StatusServiceUnavailable ||
			apiErr.Code == http.StatusGatewayTimeout
	}
	if errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) {
		return true
	}
	var netErr net.Error
	if errors.As(err, &netErr) && netErr.Timeout() {
		return true
	}
	lower := strings.ToLower(err.Error())
	for _, needle := range []string{
		"connection reset",
		"broken pipe",
		"forcibly closed",
		"tls handshake timeout",
		"eof",
		"connection refused",
		"use of closed network connection",
	} {
		if strings.Contains(lower, needle) {
			return true
		}
	}
	return false
}

func doWithRetry(fn func() error) error {
	var err error
	backoff := time.Second
	for attempt := 0; attempt < 4; attempt++ {
		err = fn()
		if err == nil || !isTransientNetErr(err) {
			return err
		}
		if attempt < 3 {
			time.Sleep(backoff)
			backoff *= 2
		}
	}
	return err
}

func (c *Client) doTunnelWithContext(ctx context.Context, method, fullURL, xsrfToken, clientAgent string, out any) error {
	if clientAgent == "" {
		clientAgent = "colab-cli"
	}
	return doWithRetry(func() error {
		req, err := http.NewRequestWithContext(ctx, method, fullURL, nil)
		if err != nil {
			return err
		}
		req.Header.Set("Authorization", "Bearer "+c.AccessToken)
		req.Header.Set("Accept", "application/json")
		req.Header.Set("X-Colab-Client-Agent", clientAgent)
		if xsrfToken != "" {
			req.Header.Set("X-Goog-Colab-Token", xsrfToken)
		}

		resp, err := c.HTTPClient.Do(req)
		if err != nil {
			return err
		}
		defer resp.Body.Close()

		data, err := io.ReadAll(io.LimitReader(resp.Body, 2<<20))
		if err != nil {
			return err
		}
		if resp.StatusCode < 200 || resp.StatusCode >= 300 {
			return &APIError{Code: resp.StatusCode, Message: cleanColabErrorBody(resp.StatusCode, data)}
		}
		if out != nil {
			cleaned := stripXSSIPrefix(data)
			if len(cleaned) > 0 {
				if err := common.Unmarshal(cleaned, out); err != nil {
					return fmt.Errorf("colab: decode tunnel response: %w", err)
				}
			}
		}
		return nil
	})
}

func (c *Client) doTunnel(method, fullURL, xsrfToken string, out any) error {
	return c.doTunnelWithContext(context.Background(), method, fullURL, xsrfToken, "colab-cli", out)
}

// AccountInfo describes eligible accelerators and balance from Colab user-info / ccu-info.
type AccountInfo struct {
	EligibleGPUs     []string `json:"eligibleGpus"`
	EligibleTPUs     []string `json:"eligibleTpus"`
	SubscriptionTier string   `json:"subscriptionTier"`
	CurrentBalance   float64  `json:"currentBalance"`
	BalanceKnown     bool     `json:"balanceKnown"`
}

func normalizeColabKey(key string) string {
	key = strings.ToLower(strings.TrimSpace(key))
	return strings.NewReplacer("_", "", "-", "").Replace(key)
}

func parseColabFloat(v any) (float64, bool) {
	switch val := v.(type) {
	case float64:
		return val, true
	case float32:
		return float64(val), true
	case int:
		return float64(val), true
	case int64:
		return float64(val), true
	case json.Number:
		if parsed, err := val.Float64(); err == nil {
			return parsed, true
		}
	case []any:
		for _, item := range val {
			if parsed, ok := parseColabFloat(item); ok {
				return parsed, true
			}
		}
	case string:
		trimmed := strings.TrimSpace(val)
		if trimmed == "" {
			return 0, false
		}
		// Accept "1,234.50", "$12.00" and "12 CCU".
		cleaned := strings.TrimSpace(strings.Trim(trimmed, "$€£₺"))
		cleaned = strings.ReplaceAll(cleaned, ",", "")
		var parsed float64
		if _, err := fmt.Sscanf(cleaned, "%f", &parsed); err == nil {
			return parsed, true
		}
	case map[string]any:
		// Support Protobuf Decimal / Money / Wrapper objects ({units, nanos}, {value}, {amount}, {balance})
		units, hasUnits := parseColabFloat(val["units"])
		nanos, hasNanos := parseColabFloat(val["nanos"])
		if hasUnits || hasNanos {
			return units + nanos/1e9, true
		}
		for _, k := range []string{"value", "amount", "balance", "remaining"} {
			if sub, ok := val[k]; ok {
				if f, ok2 := parseColabFloat(sub); ok2 {
					return f, true
				}
			}
		}
	}
	return 0, false
}

func parseColabTier(v any) string {
	switch val := v.(type) {
	case string:
		return strings.TrimSpace(val)
	case float64:
		switch int(val) {
		case 1:
			return "SUBSCRIPTION_TIER_PRO"
		case 2:
			return "SUBSCRIPTION_TIER_PRO_PLUS"
		case 3:
			return "SUBSCRIPTION_TIER_ENTERPRISE"
		case 0:
			return "SUBSCRIPTION_TIER_NONE"
		default:
			if int(val) > 0 {
				return "SUBSCRIPTION_TIER_PRO"
			}
		}
	}
	return ""
}

func extractColabAccountInfoFromMap(raw map[string]any, target *AccountInfo) {
	if len(raw) == 0 || target == nil {
		return
	}
	appendUnique := func(dst *[]string, items ...string) {
		seen := make(map[string]bool, len(*dst))
		for _, existing := range *dst {
			seen[strings.ToUpper(strings.TrimSpace(existing))] = true
		}
		for _, item := range items {
			trimmed := strings.TrimSpace(item)
			if trimmed == "" {
				continue
			}
			key := strings.ToUpper(trimmed)
			if !seen[key] {
				*dst = append(*dst, trimmed)
				seen[key] = true
			}
		}
	}

	lookupNorm := func(m map[string]any, normKey string) (any, bool) {
		for k, v := range m {
			if normalizeColabKey(k) == normKey {
				return v, true
			}
		}
		return nil, false
	}

	if rawGPUs, ok := lookupNorm(raw, "eligiblegpus"); ok {
		if gpus, ok := rawGPUs.([]any); ok {
			for _, item := range gpus {
				if s, ok := item.(string); ok {
					appendUnique(&target.EligibleGPUs, s)
				}
			}
		}
	}
	if rawTPUs, ok := lookupNorm(raw, "eligibletpus"); ok {
		if tpus, ok := rawTPUs.([]any); ok {
			for _, item := range tpus {
				if s, ok := item.(string); ok {
					appendUnique(&target.EligibleTPUs, s)
				}
			}
		}
	}
	if rawAccels, ok := lookupNorm(raw, "eligibleaccelerators"); ok {
		if accels, ok := rawAccels.([]any); ok {
			for _, entry := range accels {
				m, ok := entry.(map[string]any)
				if !ok {
					continue
				}
				variant := strings.ToUpper(strings.TrimSpace(fmt.Sprint(m["variant"])))
				models, _ := m["models"].([]any)
				for _, modelItem := range models {
					modelStr, ok := modelItem.(string)
					if !ok || strings.TrimSpace(modelStr) == "" {
						continue
					}
					if strings.Contains(variant, "TPU") {
						appendUnique(&target.EligibleTPUs, modelStr)
					} else {
						appendUnique(&target.EligibleGPUs, modelStr)
					}
				}
			}
		}
	}

	if rawTier, ok := lookupNorm(raw, "subscriptiontier"); ok {
		if tier := parseColabTier(rawTier); tier != "" {
			if target.SubscriptionTier == "" || strings.EqualFold(target.SubscriptionTier, "SUBSCRIPTION_TIER_NONE") {
				target.SubscriptionTier = tier
			}
		}
	}

	// Google AI Pro / Colab Pro / PAYG expose balance across different camelCase or snake_case fields.
	balanceKeys := []string{
		"paidcomputeunitsbalance",
		"procomputeunitsbalance",
		"computeunitsbalance",
		"currentbalance",
		"remainingbalance",
		"ccubalance",
		"totalbalance",
		"remainingcomputeunits",
		"availablecomputeunits",
		"freecomputeunitsbalance",
	}
	for _, key := range balanceKeys {
		if rawVal, exists := lookupNorm(raw, key); exists {
			if val, ok := parseColabFloat(rawVal); ok {
				target.BalanceKnown = true
				if val > target.CurrentBalance {
					target.CurrentBalance = val
				}
			}
		}
	}

	// Sum nested paid/free quota blocks if present.
	nestedSum := 0.0
	nestedFound := false
	for _, blockKey := range []string{"paidccuquotainfo", "freeccuquotainfo", "ccuquotainfo", "computeunitsquota", "computeunits", "ccuinfo", "ccuconsumptioninfo"} {
		if rawBlock, exists := lookupNorm(raw, blockKey); exists {
			if block, ok := rawBlock.(map[string]any); ok {
				for _, subKey := range []string{"paidcomputeunitsbalance", "procomputeunitsbalance", "remainingccu", "remainingbalance", "currentbalance", "remainingcomputeunits", "balance", "remainingtokens"} {
					if rawSub, ok2 := lookupNorm(block, subKey); ok2 {
						if val, ok3 := parseColabFloat(rawSub); ok3 {
							nestedFound = true
							if val > 0 {
								nestedSum += val
								break
							}
						}
					}
				}
			}
		}
	}
	if nestedFound {
		target.BalanceKnown = true
		if nestedSum > target.CurrentBalance {
			target.CurrentBalance = nestedSum
		}
	}

	// Endpoint versions wrap the account payload differently (data, user,
	// accounts, subscription, ccu, quota...). Walk the entire tree taking the
	// highest balance so Google AI Pro / Colab Pro accounts never drop to 0.00.
	if val, found := findColabBalanceDeep(raw, 0); found {
		target.BalanceKnown = true
		if val > target.CurrentBalance {
			target.CurrentBalance = val
		}
	}
	if target.SubscriptionTier == "" || strings.EqualFold(target.SubscriptionTier, "SUBSCRIPTION_TIER_NONE") {
		if tier := findColabTierDeep(raw, 0); tier != "" {
			target.SubscriptionTier = tier
		}
	}
	if len(target.EligibleGPUs) == 0 {
		for _, gpu := range findColabStringListDeep(raw, "eligiblegpus", 0) {
			appendUnique(&target.EligibleGPUs, gpu)
		}
	}
	if len(target.EligibleTPUs) == 0 {
		for _, tpu := range findColabStringListDeep(raw, "eligibletpus", 0) {
			appendUnique(&target.EligibleTPUs, tpu)
		}
	}
}

func findColabStringListDeep(node any, key string, depth int) []string {
	if depth > 4 {
		return nil
	}
	targetNorm := normalizeColabKey(key)
	switch v := node.(type) {
	case map[string]any:
		for mapKey, value := range v {
			if normalizeColabKey(mapKey) == targetNorm {
				if items, ok := value.([]any); ok {
					out := make([]string, 0, len(items))
					for _, item := range items {
						if s, ok := item.(string); ok && strings.TrimSpace(s) != "" {
							out = append(out, strings.TrimSpace(s))
						}
					}
					if len(out) > 0 {
						return out
					}
				}
			}
		}
		for _, value := range v {
			if out := findColabStringListDeep(value, key, depth+1); len(out) > 0 {
				return out
			}
		}
	case []any:
		for _, value := range v {
			if out := findColabStringListDeep(value, key, depth+1); len(out) > 0 {
				return out
			}
		}
	}
	return nil
}

var colabBalanceKeys = map[string]bool{
	"paidcomputeunitsbalance": true,
	"paidcomputeunits":        true,
	"procomputeunitsbalance":  true,
	"freecomputeunitsbalance": true,
	"currentbalance":          true,
	"remainingbalance":        true,
	"computeunitsbalance":     true,
	"computeunits":            true,
	"computebalance":          true,
	"remainingcomputeunits":   true,
	"availablecomputeunits":   true,
	"ccubalance":              true,
	"totalbalance":            true,
	"remainingccu":            true,
	"remainingtokens":         true,
	"paidccu":                 true,
	"freeccu":                 true,
	"balance":                 true,
}

func findColabBalanceDeep(node any, depth int) (float64, bool) {
	if depth > 6 {
		return 0, false
	}
	best := 0.0
	found := false
	switch v := node.(type) {
	case map[string]any:
		for key, value := range v {
			if colabBalanceKeys[normalizeColabKey(key)] {
				if val, ok := parseColabFloat(value); ok {
					if !found || val > best {
						best = val
						found = true
					}
				} else if val, ok := findColabBalanceDeep(value, depth+1); ok {
					if !found || val > best {
						best = val
						found = true
					}
				}
			}
		}
		for _, value := range v {
			if val, ok := findColabBalanceDeep(value, depth+1); ok {
				if !found || val > best {
					best = val
					found = true
				}
			}
		}
	case []any:
		for _, value := range v {
			if val, ok := findColabBalanceDeep(value, depth+1); ok {
				if !found || val > best {
					best = val
					found = true
				}
			}
		}
	}
	return best, found
}

func findColabTierDeep(node any, depth int) string {
	if depth > 4 {
		return ""
	}
	switch v := node.(type) {
	case map[string]any:
		for k, val := range v {
			nk := normalizeColabKey(k)
			if nk == "subscriptiontier" || nk == "colabtier" || nk == "tier" {
				if tier := parseColabTier(val); tier != "" && !strings.EqualFold(tier, "SUBSCRIPTION_TIER_NONE") {
					return tier
				}
			}
		}
		for _, value := range v {
			if tier := findColabTierDeep(value, depth+1); tier != "" {
				return tier
			}
		}
	case []any:
		for _, value := range v {
			if tier := findColabTierDeep(value, depth+1); tier != "" {
				return tier
			}
		}
	}
	return ""
}

func appendQueryParam(rawURL, key, val string) string {
	if strings.Contains(rawURL, key+"=") {
		return rawURL
	}
	sep := "?"
	if strings.Contains(rawURL, "?") {
		sep = "&"
	}
	return rawURL + sep + key + "=" + val
}

// GetAccountInfo fetches eligible GPUs/TPUs, subscription tier, and live Compute Units balance
// by querying Colab's modern /v1/user-info?get_ccu_consumption_info=true endpoint (used for
// Google AI Pro / Colab Pro) and merging with the consumer tunnel /tun/m/ccu-info endpoint.
func (c *Client) GetAccountInfo() (*AccountInfo, error) {
	return c.GetAccountInfoWithContext(context.Background())
}

// GetAccountInfoWithContext is the context-aware version of GetAccountInfo.
func (c *Client) GetAccountInfoWithContext(ctx context.Context) (*AccountInfo, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	tunnelBase := strings.TrimRight(c.TunnelBaseURL, "/")
	if tunnelBase == "" {
		tunnelBase = DefaultTunnelBaseURL
	}
	userInfoURL := strings.TrimSpace(c.UserInfoURL)
	if userInfoURL == "" && tunnelBase == DefaultTunnelBaseURL {
		userInfoURL = DefaultUserInfoURL
	}

	info := &AccountInfo{}
	var (
		gotAny   bool
		firstErr error
	)

	// 1. Query modern Colab PA user-info endpoint with get_ccu_consumption_info=true
	//    so paidComputeUnitsBalance is populated for Google AI Pro / Colab Pro accounts.
	if userInfoURL != "" && (tunnelBase == DefaultTunnelBaseURL || userInfoURL != DefaultUserInfoURL) {
		ccuUserInfoURL := appendQueryParam(userInfoURL, "get_ccu_consumption_info", "true")
		var userInfoRaw map[string]any
		err := c.doTunnelWithContext(ctx, http.MethodGet, ccuUserInfoURL, "", "vscode", &userInfoRaw)
		if err != nil || len(userInfoRaw) == 0 {
			// Fallback with colab-cli agent and/or plain URL
			userInfoRaw = nil
			err = c.doTunnelWithContext(ctx, http.MethodGet, ccuUserInfoURL, "", "colab-cli", &userInfoRaw)
		}
		if err != nil || len(userInfoRaw) == 0 {
			userInfoRaw = nil
			err = c.doTunnelWithContext(ctx, http.MethodGet, userInfoURL, "", "colab-cli", &userInfoRaw)
		}
		if err == nil && len(userInfoRaw) > 0 {
			extractColabAccountInfoFromMap(userInfoRaw, info)
			gotAny = true
		} else if err != nil {
			firstErr = err
		}
	}

	// 2. Query tunnel /ccu-info endpoint and merge highest balance + full eligible GPUs/TPUs.
	var ccuRaw map[string]any
	if err := c.doTunnelWithContext(ctx, http.MethodGet, tunnelBase+"/ccu-info?authuser=0", "", "colab-cli", &ccuRaw); err == nil && len(ccuRaw) > 0 {
		extractColabAccountInfoFromMap(ccuRaw, info)
		gotAny = true
	} else if err != nil && firstErr == nil {
		firstErr = err
	}

	if !gotAny {
		if firstErr != nil {
			return nil, firstErr
		}
		return nil, errors.New("colab: empty account info response")
	}
	return info, nil
}

// TestConnection verifies Colab OAuth credentials against the consumer Colab tunnel API
// (/tun/m/ccu-info) and falls back to the Colab Public API (/runtimes).
func (c *Client) TestConnection() (int, error) {
	tunnelBase := strings.TrimRight(c.TunnelBaseURL, "/")
	if tunnelBase == "" {
		tunnelBase = DefaultTunnelBaseURL
	}
	var ccuOut map[string]any
	if err := c.doTunnel(http.MethodGet, tunnelBase+"/ccu-info?authuser=0", "", &ccuOut); err == nil {
		return 1, nil
	} else {
		var listOut struct {
			Runtimes []Runtime `json:"runtimes"`
		}
		if pubErr := c.do(http.MethodGet, "/runtimes", nil, &listOut); pubErr == nil {
			return len(listOut.Runtimes), nil
		}
		return 0, err
	}
}

type ConnectionInfo struct {
	URL   string `json:"url"`
	Token string `json:"token"`
}

type Runtime struct {
	Name           string         `json:"name"`
	State          string         `json:"state"`
	ConnectionInfo ConnectionInfo `json:"connectionInfo"`
	ProxyURL       string         `json:"proxyUrl"`
}

type tunnelAssignResponse struct {
	Endpoint         string `json:"endpoint"`
	Token            string `json:"token"`
	RuntimeProxyInfo *struct {
		URL   string `json:"url"`
		Token string `json:"token"`
	} `json:"runtimeProxyInfo"`
}

// CreateRuntime provisions a Colab runtime via the consumer Colab Tunnel API (/tun/m/assign).
func (c *Client) CreateRuntime(accelerator string) (*Runtime, error) {
	spec := LookupAccelerator(accelerator)
	return c.CreateRuntimeWithOptions(accelerator, spec.HighMem)
}

func (c *Client) tryAssign(tunnelBase, variant, accelerator string, highMem bool) (*Runtime, error) {
	q := url.Values{}
	q.Set("authuser", "0")
	q.Set("nbh", uuidToWebSafeBase64(uuid.New().String()))
	if variant != "" {
		q.Set("variant", variant)
	}
	if accelerator != "" {
		q.Set("accelerator", accelerator)
	}
	if highMem {
		q.Set("shape", "hm")
	}

	assignURL := tunnelBase + "/assign?" + q.Encode()
	var assignRes tunnelAssignResponse
	if err := c.doTunnel(http.MethodGet, assignURL, "", &assignRes); err != nil {
		return nil, err
	}

	if assignRes.Endpoint == "" || assignRes.RuntimeProxyInfo == nil || assignRes.RuntimeProxyInfo.URL == "" {
		if assignRes.Token == "" {
			return nil, fmt.Errorf("colab: assign did not return an XSRF token")
		}
		var postRes tunnelAssignResponse
		if err := c.doTunnel(http.MethodPost, assignURL, assignRes.Token, &postRes); err != nil {
			return nil, err
		}
		assignRes = postRes
	}

	if assignRes.Endpoint == "" || assignRes.RuntimeProxyInfo == nil || assignRes.RuntimeProxyInfo.URL == "" {
		return nil, fmt.Errorf("colab: assign succeeded without endpoint/runtimeProxyInfo")
	}

	return &Runtime{
		Name:  assignRes.Endpoint,
		State: "RUNNING",
		ConnectionInfo: ConnectionInfo{
			URL:   assignRes.RuntimeProxyInfo.URL,
			Token: assignRes.RuntimeProxyInfo.Token,
		},
		ProxyURL: assignRes.RuntimeProxyInfo.URL,
	}, nil
}

// CreateRuntimeWithOptions provisions a Colab runtime with explicit High-RAM (shape=hm) control.
func (c *Client) CreateRuntimeWithOptions(accelerator string, highRAM bool) (*Runtime, error) {
	spec := LookupAccelerator(accelerator)
	tunnelBase := strings.TrimRight(c.TunnelBaseURL, "/")
	if tunnelBase == "" {
		tunnelBase = DefaultTunnelBaseURL
	}

	wantHighMem := (highRAM || spec.HighMem) && !spec.SingleShape
	type assignAttempt struct {
		variant string
		acc     string
		hm      bool
	}
	var attempts []assignAttempt
	seen := make(map[assignAttempt]bool)
	addAttempt := func(variant, acc string, hm bool) {
		a := assignAttempt{variant: variant, acc: acc, hm: hm}
		if !seen[a] {
			seen[a] = true
			attempts = append(attempts, a)
		}
	}

	addAttempt(spec.TunnelVariant, spec.TunnelAccelerator, wantHighMem)
	if wantHighMem && !spec.HighMem {
		addAttempt(spec.TunnelVariant, spec.TunnelAccelerator, false)
	}
	if spec.Kind == "tpu" {
		for _, fallbackAcc := range []string{"V6E1", "V5E1", "V28", ""} {
			addAttempt("TPU", fallbackAcc, false)
		}
	}

	var lastErr error
	for i, att := range attempts {
		var rt *Runtime
		var err error
		for retry := 0; retry < 3; retry++ {
			rt, err = c.tryAssign(tunnelBase, att.variant, att.acc, att.hm)
			if err == nil {
				return rt, nil
			}
			var apiErr *APIError
			if errors.As(err, &apiErr) && (apiErr.Code == http.StatusServiceUnavailable || apiErr.Code == http.StatusBadGateway || apiErr.Code == http.StatusTooManyRequests) && retry < 2 {
				time.Sleep(time.Duration(3*(retry+1)) * time.Second)
				continue
			}
			break
		}
		lastErr = err
		var apiErr *APIError
		retryableNext := errors.As(err, &apiErr) && (apiErr.Code == http.StatusBadRequest || apiErr.Code == http.StatusServiceUnavailable || apiErr.Code == http.StatusBadGateway || apiErr.Code == http.StatusTooManyRequests)
		if !retryableNext || i == len(attempts)-1 {
			return nil, err
		}
	}
	return nil, lastErr
}

// GetRuntime retrieves runtime state and connectionInfo (proxy URL & token).
func (c *Client) GetRuntime(name string) (*Runtime, error) {
	path := "/" + strings.TrimLeft(name, "/")
	var out Runtime
	if err := c.do(http.MethodGet, path, nil, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// KeepAliveKernel pings the runtime Jupyter API and Colab tunnel keep-alive endpoint
// so long-running background training jobs are not reaped as idle after ~12 minutes.
func (c *Client) KeepAliveKernel(endpointName, proxyURL, proxyToken, kernelID string) error {
	if strings.TrimSpace(proxyURL) != "" {
		target := strings.TrimRight(proxyURL, "/") + "/api/kernels"
		if strings.TrimSpace(kernelID) != "" {
			target = target + "/" + url.PathEscape(strings.TrimSpace(kernelID))
		}
		if req, err := http.NewRequest(http.MethodGet, target, nil); err == nil {
			if proxyToken != "" {
				req.Header.Set("X-Colab-Runtime-Proxy-Token", proxyToken)
			}
			req.Header.Set("X-Colab-Client-Agent", "vscode")
			client := c.HTTPClient
			if client == nil {
				client = http.DefaultClient
			}
			if resp, doErr := client.Do(req); doErr == nil {
				_, _ = io.Copy(io.Discard, resp.Body)
				_ = resp.Body.Close()
			}
		}
	}
	trimmed := strings.TrimSpace(endpointName)
	if trimmed != "" && !strings.Contains(trimmed, "/") {
		tunnelBase := strings.TrimRight(c.TunnelBaseURL, "/")
		if tunnelBase == "" {
			tunnelBase = DefaultTunnelBaseURL
		}
		kaURL := fmt.Sprintf("%s/keep-alive/%s?authuser=0", tunnelBase, url.PathEscape(trimmed))
		var out map[string]any
		_ = c.doTunnel(http.MethodGet, kaURL, "", &out)
	}
	return nil
}

// RefreshRuntimeProxyToken fetches a fresh Colab runtime proxy token for an existing
// endpoint so long-running training polls do not fail with HTTP 401/404 when the initial
// short-lived proxy token expires.
func (c *Client) RefreshRuntimeProxyToken(endpointName string) (string, string, error) {
	trimmed := strings.TrimSpace(endpointName)
	if trimmed == "" {
		return "", "", fmt.Errorf("colab: empty endpoint name")
	}
	if !strings.Contains(trimmed, "/") {
		tunnelBase := strings.TrimRight(c.TunnelBaseURL, "/")
		if tunnelBase == "" {
			tunnelBase = DefaultTunnelBaseURL
		}
		q := url.Values{}
		q.Set("authuser", "0")
		q.Set("endpoint", trimmed)
		refreshURL := tunnelBase + "/runtime-proxy-token?" + q.Encode()
		var res struct {
			Token string `json:"token"`
			URL   string `json:"url"`
		}
		if err := c.doTunnel(http.MethodGet, refreshURL, "", &res); err == nil && strings.TrimSpace(res.Token) != "" {
			return strings.TrimSpace(res.URL), strings.TrimSpace(res.Token), nil
		}
	}
	rt, err := c.GetRuntime(trimmed)
	if err != nil {
		return "", "", err
	}
	return strings.TrimSpace(rt.ConnectionInfo.URL), strings.TrimSpace(rt.ConnectionInfo.Token), nil
}

// DeleteRuntime terminates a Colab runtime via tunnel unassign or Public API DELETE.
func (c *Client) DeleteRuntime(name string) error {
	trimmed := strings.TrimSpace(name)
	if trimmed == "" {
		return nil
	}
	isNotFound := func(err error) bool {
		var apiErr *APIError
		return errors.As(err, &apiErr) && apiErr.Code == http.StatusNotFound
	}
	if !strings.Contains(trimmed, "/") {
		tunnelBase := strings.TrimRight(c.TunnelBaseURL, "/")
		if tunnelBase == "" {
			tunnelBase = DefaultTunnelBaseURL
		}
		unassignURL := fmt.Sprintf("%s/unassign/%s?authuser=0", tunnelBase, url.PathEscape(trimmed))
		var getRes struct {
			Token string `json:"token"`
		}
		if err := c.doTunnel(http.MethodGet, unassignURL, "", &getRes); err != nil {
			if isNotFound(err) {
				return nil
			}
			return err
		}
		if getRes.Token == "" {
			return nil
		}
		if err := c.doTunnel(http.MethodPost, unassignURL, getRes.Token, nil); err != nil {
			if isNotFound(err) {
				return nil
			}
			return err
		}
		return nil
	}
	path := "/" + strings.TrimLeft(trimmed, "/")
	if err := c.do(http.MethodDelete, path, nil, nil); err != nil {
		if isNotFound(err) {
			return nil
		}
		return err
	}
	return nil
}

// UploadFile uploads a text file (such as serve.py) to the runtime's Jupyter server.
func (c *Client) UploadFile(proxyURL, proxyToken, filePath, content string) error {
	target := strings.TrimRight(proxyURL, "/") + "/api/contents/" + strings.TrimLeft(filePath, "/")
	payload, err := common.Marshal(map[string]any{
		"type":    "file",
		"format":  "text",
		"content": content,
	})
	if err != nil {
		return err
	}
	return doWithRetry(func() error {
		req, err := http.NewRequest(http.MethodPut, target, bytes.NewReader(payload))
		if err != nil {
			return err
		}
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("X-Colab-Client-Agent", "colab-cli")
		if proxyToken != "" {
			req.Header.Set("X-Colab-Runtime-Proxy-Token", proxyToken)
		}

		resp, err := c.HTTPClient.Do(req)
		if err != nil {
			return err
		}
		defer resp.Body.Close()
		if resp.StatusCode < 200 || resp.StatusCode >= 300 {
			raw, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
			return &APIError{Code: resp.StatusCode, Message: string(raw)}
		}
		return nil
	})
}

// StartKernel starts a Python Jupyter kernel on the Colab runtime.
func (c *Client) StartKernel(proxyURL, proxyToken string) (string, error) {
	target := strings.TrimRight(proxyURL, "/") + "/api/kernels"
	payload, err := common.Marshal(map[string]any{"name": "python3"})
	if err != nil {
		return "", err
	}
	var kernelID string
	err = doWithRetry(func() error {
		req, err := http.NewRequest(http.MethodPost, target, bytes.NewReader(payload))
		if err != nil {
			return err
		}
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("X-Colab-Client-Agent", "colab-cli")
		if proxyToken != "" {
			req.Header.Set("X-Colab-Runtime-Proxy-Token", proxyToken)
		}

		resp, err := c.HTTPClient.Do(req)
		if err != nil {
			return err
		}
		defer resp.Body.Close()
		raw, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
		if resp.StatusCode < 200 || resp.StatusCode >= 300 {
			return &APIError{Code: resp.StatusCode, Message: string(raw)}
		}
		var kernel struct {
			ID string `json:"id"`
		}
		_ = common.Unmarshal(raw, &kernel)
		kernelID = kernel.ID
		return nil
	})
	return kernelID, err
}

// ExecuteCode runs Python code in an active Jupyter kernel over WebSocket channels.
func (c *Client) ExecuteCode(proxyURL, proxyToken, kernelID, code string) error {
	if strings.TrimSpace(proxyURL) == "" || strings.TrimSpace(kernelID) == "" {
		return fmt.Errorf("colab: proxyURL and kernelID are required")
	}
	return doWithRetry(func() error {
		return c.executeCodeOnce(proxyURL, proxyToken, kernelID, code)
	})
}

func (c *Client) executeCodeOnce(proxyURL, proxyToken, kernelID, code string) error {
	wsBase := strings.TrimRight(proxyURL, "/")
	if strings.HasPrefix(wsBase, "https://") {
		wsBase = "wss://" + strings.TrimPrefix(wsBase, "https://")
	} else if strings.HasPrefix(wsBase, "http://") {
		wsBase = "ws://" + strings.TrimPrefix(wsBase, "http://")
	}
	sessionID := uuid.New().String()
	msgID := uuid.New().String()
	wsURL := fmt.Sprintf("%s/api/kernels/%s/channels?session_id=%s", wsBase, url.PathEscape(kernelID), url.QueryEscape(sessionID))

	headers := http.Header{}
	headers.Set("X-Colab-Client-Agent", "colab-cli")
	if proxyToken != "" {
		headers.Set("X-Colab-Runtime-Proxy-Token", proxyToken)
	}
	dialer := websocket.Dialer{HandshakeTimeout: 15 * time.Second}
	conn, _, err := dialer.Dial(wsURL, headers)
	if err != nil {
		return fmt.Errorf("colab: websocket dial failed: %w", err)
	}
	defer conn.Close()

	reqMsg := map[string]any{
		"header": map[string]any{
			"msg_id":   msgID,
			"username": "colab",
			"session":  sessionID,
			"date":     time.Now().UTC().Format(time.RFC3339),
			"msg_type": "execute_request",
			"version":  "5.3",
		},
		"parent_header": map[string]any{},
		"metadata":      map[string]any{},
		"content": map[string]any{
			"code":             code,
			"silent":           false,
			"store_history":    false,
			"user_expressions": map[string]any{},
			"allow_stdin":      false,
		},
		"buffers": []any{},
		"channel": "shell",
	}
	payload, err := common.Marshal(reqMsg)
	if err != nil {
		return err
	}
	if err := conn.WriteMessage(websocket.TextMessage, payload); err != nil {
		return fmt.Errorf("colab: write execute_request: %w", err)
	}

	_ = conn.SetReadDeadline(time.Now().Add(15 * time.Second))
	var gotReply, gotIdle bool
	var execErrText string
	var readErr error
	for {
		_, msgBytes, err := conn.ReadMessage()
		if err != nil {
			readErr = err
			break
		}
		var env struct {
			MsgType string `json:"msg_type"`
			Parent  struct {
				MsgID string `json:"msg_id"`
			} `json:"parent_header"`
			Content struct {
				Status         string `json:"status"`
				ExecutionState string `json:"execution_state"`
				EName          string `json:"ename"`
				EValue         string `json:"evalue"`
			} `json:"content"`
		}
		if common.Unmarshal(msgBytes, &env) == nil && env.Parent.MsgID == msgID {
			switch env.MsgType {
			case "error":
				execErrText = strings.TrimSpace(env.Content.EName + ": " + env.Content.EValue)
			case "execute_reply":
				gotReply = true
				if env.Content.Status == "error" && execErrText == "" {
					execErrText = strings.TrimSpace(env.Content.EName + ": " + env.Content.EValue)
				}
			case "status":
				if env.Content.ExecutionState == "idle" {
					gotIdle = true
				}
			}
			if gotReply || gotIdle {
				break
			}
		}
	}
	if execErrText != "" {
		return fmt.Errorf("colab: kernel execution error: %s", execErrText)
	}
	if !gotReply && !gotIdle {
		if readErr != nil {
			return fmt.Errorf("colab: kernel execution did not confirm completion: %w", readErr)
		}
		return fmt.Errorf("colab: kernel execution did not confirm completion")
	}
	return nil
}

// ReadFile reads a text file from the runtime's Jupyter contents API.
func (c *Client) ReadFile(proxyURL, proxyToken, filePath string) (string, error) {
	target := strings.TrimRight(proxyURL, "/") + "/api/contents/" + strings.TrimLeft(filePath, "/") + "?content=1"
	var content string
	err := doWithRetry(func() error {
		req, err := http.NewRequest(http.MethodGet, target, nil)
		if err != nil {
			return err
		}
		req.Header.Set("Accept", "application/json")
		req.Header.Set("X-Colab-Client-Agent", "colab-cli")
		if proxyToken != "" {
			req.Header.Set("X-Colab-Runtime-Proxy-Token", proxyToken)
		}
		resp, err := c.HTTPClient.Do(req)
		if err != nil {
			return err
		}
		defer resp.Body.Close()
		raw, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
		if err != nil {
			return err
		}
		if resp.StatusCode < 200 || resp.StatusCode >= 300 {
			return &APIError{Code: resp.StatusCode, Message: strings.TrimSpace(string(raw))}
		}
		var out struct {
			Content string `json:"content"`
		}
		if err := common.Unmarshal(raw, &out); err != nil {
			return err
		}
		content = out.Content
		return nil
	})
	return content, err
}

// UploadBinaryFile uploads raw binary data (base64-encoded via Jupyter Contents API)
// to the Colab runtime so datasets or local model weights work even when the host
// server is not publicly reachable.
func (c *Client) UploadBinaryFile(proxyURL, proxyToken, filePath string, data []byte) error {
	if strings.TrimSpace(proxyURL) == "" {
		return fmt.Errorf("colab: empty runtime proxy URL")
	}
	target := strings.TrimRight(proxyURL, "/") + "/api/contents/" + strings.TrimLeft(filePath, "/")
	payload, err := common.Marshal(map[string]any{
		"type":    "file",
		"format":  "base64",
		"content": base64.StdEncoding.EncodeToString(data),
	})
	if err != nil {
		return err
	}
	return doWithRetry(func() error {
		req, err := http.NewRequest(http.MethodPut, target, bytes.NewReader(payload))
		if err != nil {
			return err
		}
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("X-Colab-Client-Agent", "colab-cli")
		if proxyToken != "" {
			req.Header.Set("X-Colab-Runtime-Proxy-Token", proxyToken)
		}
		resp, err := c.HTTPClient.Do(req)
		if err != nil {
			return err
		}
		defer resp.Body.Close()
		if resp.StatusCode < 200 || resp.StatusCode >= 300 {
			raw, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
			return &APIError{Code: resp.StatusCode, Message: string(raw)}
		}
		return nil
	})
}

// DownloadBinaryFile downloads a binary file (e.g. output.zip) from the Colab
// runtime's Jupyter Contents API.
func (c *Client) DownloadBinaryFile(proxyURL, proxyToken, filePath string) ([]byte, error) {
	if strings.TrimSpace(proxyURL) == "" {
		return nil, fmt.Errorf("colab: empty runtime proxy URL")
	}
	target := strings.TrimRight(proxyURL, "/") + "/api/contents/" + strings.TrimLeft(filePath, "/") + "?content=1&format=base64"
	var decoded []byte
	err := doWithRetry(func() error {
		req, err := http.NewRequest(http.MethodGet, target, nil)
		if err != nil {
			return err
		}
		req.Header.Set("Accept", "application/json")
		req.Header.Set("X-Colab-Client-Agent", "colab-cli")
		if proxyToken != "" {
			req.Header.Set("X-Colab-Runtime-Proxy-Token", proxyToken)
		}
		resp, err := c.HTTPClient.Do(req)
		if err != nil {
			return err
		}
		defer resp.Body.Close()
		raw, err := io.ReadAll(io.LimitReader(resp.Body, 512<<20))
		if err != nil {
			return err
		}
		if resp.StatusCode < 200 || resp.StatusCode >= 300 {
			return &APIError{Code: resp.StatusCode, Message: strings.TrimSpace(string(raw))}
		}
		var out struct {
			Content string `json:"content"`
			Format  string `json:"format"`
		}
		if err := common.Unmarshal(raw, &out); err != nil {
			return err
		}
		if out.Format == "base64" {
			b, decErr := base64.StdEncoding.DecodeString(strings.ReplaceAll(out.Content, "\n", ""))
			if decErr != nil {
				return decErr
			}
			decoded = b
			return nil
		}
		decoded = []byte(out.Content)
		return nil
	})
	return decoded, err
}
