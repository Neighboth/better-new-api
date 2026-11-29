package service

import (
	"fmt"
	"strings"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/setting/operation_setting"
)

type ToolDefinition struct {
	Type     string       `json:"type"`
	Function FunctionSpec `json:"function"`
}

type FunctionSpec struct {
	Name        string         `json:"name"`
	Description string         `json:"description"`
	Parameters  map[string]any `json:"parameters"`
}

// LiveSupportToolActivityLabel returns a localized-key friendly status message
// displayed inside the live support typing indicator while the tool runs.
func LiveSupportToolActivityLabel(name string) string {
	switch name {
	case "web_search":
		return "Searching the web..."
	case "get_user_profile":
		return "Checking account details..."
	case "get_user_usage_logs":
		return "Querying usage logs..."
	case "get_user_tokens":
		return "Checking API keys..."
	case "get_user_fine_tuning_jobs":
		return "Checking fine-tuning jobs..."
	case "get_user_tickets":
		return "Reviewing support tickets..."
	case "get_user_topups_and_redemptions":
		return "Checking billing & top-up history..."
	case "get_models_and_pricing", "get_all_models", "get_free_models":
		return "Checking models & pricing..."
	case "get_platform_status":
		return "Checking platform status..."
	case "get_current_time":
		return "Checking server time..."
	default:
		return "Running support tool..."
	}
}

func GetLiveSupportTools(ticket *model.Ticket) []ToolDefinition {
	tools := []ToolDefinition{
		{
			Type: "function",
			Function: FunctionSpec{
				Name:        "get_current_time",
				Description: "Get the current live UTC/local date, time, year, day of week, and timezone.",
			},
		},
		{
			Type: "function",
			Function: FunctionSpec{
				Name:        "get_models_and_pricing",
				Description: "Search and paginate all enabled AI models on this platform, including display names, pricing (per-call USD or token ratios), supported groups, and tags.",
				Parameters: map[string]any{
					"type": "object",
					"properties": map[string]any{
						"search":    map[string]any{"type": "string", "description": "Optional substring filter on model ID, display name, or vendor"},
						"only_free": map[string]any{"type": "boolean", "description": "If true, only return free models (0 price and 0 ratio)"},
						"page":      map[string]any{"type": "integer", "description": "1-based page number (default 1)"},
						"page_size": map[string]any{"type": "integer", "description": "Items per page, 1-50 (default 25)"},
					},
				},
			},
		},
		{
			Type: "function",
			Function: FunctionSpec{
				Name:        "get_free_models",
				Description: "Get a list of all completely free models (price and ratio are 0).",
			},
		},
		{
			Type: "function",
			Function: FunctionSpec{
				Name:        "get_platform_status",
				Description: "Get platform overview: system name, active channel count, enabled features (fine-tuning, studio, referrals, web search), and active subscription plans.",
			},
		},
	}

	// Authenticated user-scoped tools (strictly isolated to ticket.UserId).
	if ticket != nil && ticket.UserId > 0 {
		tools = append(tools,
			ToolDefinition{
				Type: "function",
				Function: FunctionSpec{
					Name:        "get_user_profile",
					Description: "Get the current authenticated user's profile: username, display name, email, role, status, group, paid balance (USD), paid usage (USD), referral/invitation balance (USD), referral usage (USD), total usage (USD), request count, active subscriptions, and affiliate stats.",
				},
			},
			ToolDefinition{
				Type: "function",
				Function: FunctionSpec{
					Name:        "get_user_usage_logs",
					Description: "Get paginated API usage, consume, top-up, and system logs for the current user (with exact model, cost USD, tokens, response latency, group, token name, and message).",
					Parameters: map[string]any{
						"type": "object",
						"properties": map[string]any{
							"page":       map[string]any{"type": "integer", "description": "1-based page number (default 1)"},
							"page_size":  map[string]any{"type": "integer", "description": "Logs per page, 1-25 (default 15)"},
							"model_name": map[string]any{"type": "string", "description": "Optional exact/partial model name filter"},
							"log_type":   map[string]any{"type": "integer", "description": "Optional log type filter (0=all, 1=topup, 2=consume, 3=manage, 4=system, 5=error)"},
						},
					},
				},
			},
			ToolDefinition{
				Type: "function",
				Function: FunctionSpec{
					Name:        "get_user_tokens",
					Description: "Get paginated API keys (masked safely, never full secrets) belonging to the current user, showing name, status, group, remaining/used quota, model limits, and expiration.",
					Parameters: map[string]any{
						"type": "object",
						"properties": map[string]any{
							"page":      map[string]any{"type": "integer", "description": "1-based page number (default 1)"},
							"page_size": map[string]any{"type": "integer", "description": "Keys per page, 1-25 (default 15)"},
						},
					},
				},
			},
			ToolDefinition{
				Type: "function",
				Function: FunctionSpec{
					Name:        "get_user_fine_tuning_jobs",
					Description: "Get paginated fine-tuning jobs belonging to the current user, showing job_id, base model, fine_tuned_model, task_type, method, gpu, status, progress, estimated/billed cost, hosting status, and any error.",
					Parameters: map[string]any{
						"type": "object",
						"properties": map[string]any{
							"page":      map[string]any{"type": "integer", "description": "1-based page number (default 1)"},
							"page_size": map[string]any{"type": "integer", "description": "Jobs per page, 1-25 (default 10)"},
						},
					},
				},
			},
			ToolDefinition{
				Type: "function",
				Function: FunctionSpec{
					Name:        "get_user_tickets",
					Description: "Get paginated support tickets created by the current user (id, title, category, priority, status, timestamps).",
					Parameters: map[string]any{
						"type": "object",
						"properties": map[string]any{
							"page":      map[string]any{"type": "integer", "description": "1-based page number (default 1)"},
							"page_size": map[string]any{"type": "integer", "description": "Tickets per page, 1-20 (default 10)"},
						},
					},
				},
			},
			ToolDefinition{
				Type: "function",
				Function: FunctionSpec{
					Name:        "get_user_topups_and_redemptions",
					Description: "Get paginated payment top-up orders belonging to the current user (trade_no, amount, payment method, status, timestamps).",
					Parameters: map[string]any{
						"type": "object",
						"properties": map[string]any{
							"page":      map[string]any{"type": "integer", "description": "1-based page number (default 1)"},
							"page_size": map[string]any{"type": "integer", "description": "Orders per page, 1-25 (default 15)"},
						},
					},
				},
			},
		)
	}

	// The web search tool exists only when the administrator enabled it for
	// live support and the installation has a search engine configured.
	if LiveSupportWebSearchEnabled() {
		tools = append(tools, ToolDefinition{
			Type: "function",
			Function: FunctionSpec{
				Name:        "web_search",
				Description: "Search the public web. Use it for fresh facts, external documentation, news, or troubleshooting links instead of guessing.",
				Parameters: map[string]any{
					"type": "object",
					"properties": map[string]any{
						"query":       map[string]any{"type": "string", "description": "The search query"},
						"max_results": map[string]any{"type": "integer", "description": "How many results to read, 1-10"},
					},
					"required": []string{"query"},
				},
			},
		})
	}
	for i := range tools {
		if tools[i].Function.Parameters == nil {
			tools[i].Function.Parameters = map[string]any{
				"type":       "object",
				"properties": map[string]any{},
			}
		}
	}
	return tools
}

// LiveSupportWebSearchEnabled reports whether live support may search the web.
func LiveSupportWebSearchEnabled() bool {
	playground := operation_setting.GetPlaygroundSetting()
	if playground == nil || !playground.WebSearchLiveEnabled {
		return false
	}
	search := operation_setting.GetOnlineSearchSetting()
	return search != nil && strings.TrimSpace(search.SearXNGURL) != ""
}

func resolveVisitorTime(ticket *model.Ticket) (time.Time, string) {
	nowUTC := time.Now().UTC()
	if ticket != nil && ticket.Id > 0 {
		if tz, ok := GlobalTicketHub.GetTicketTimezone(ticket.Id); ok {
			iana := strings.TrimSpace(tz.IANA)
			if iana != "" {
				if loc, err := time.LoadLocation(iana); err == nil && loc != nil {
					return nowUTC.In(loc), iana
				}
			}
			if tz.HasOffset && tz.OffsetMin >= -840 && tz.OffsetMin <= 840 {
				offsetSec := -tz.OffsetMin * 60
				sign := "+"
				absMin := -tz.OffsetMin
				if absMin < 0 {
					sign = "-"
					absMin = -absMin
				}
				label := fmt.Sprintf("UTC%s%02d:%02d", sign, absMin/60, absMin%60)
				if iana != "" {
					label = fmt.Sprintf("%s (%s)", iana, label)
				}
				return nowUTC.In(time.FixedZone(label, offsetSec)), label
			}
		}
	}
	localNow := time.Now()
	return localNow, localNow.Location().String()
}

// LiveSupportToolPrompt explains the assistant's live tools and data-first rules.
func LiveSupportToolPrompt(ticket *model.Ticket) string {
	var parts []string
	parts = append(parts, "AGENTIC SUPPORT TOOL GUIDELINES:")
	parts = append(parts, "- Always inspect real platform/account data with your tools BEFORE answering questions about balances, usage, logs, billing discrepancies, API keys, models, pricing, fine-tuning jobs, or tickets. Never guess or fabricate numbers.")
	parts = append(parts, "- You may call up to 30 tools per message and paginate through logs/models/jobs until you have the exact answer.")
	visitorNow, visitorTZ := resolveVisitorTime(ticket)
	parts = append(parts, fmt.Sprintf("- Visitor local date/time: %s (%s, %s). Always state dates and times in the visitor's local timezone (%s) unless they specifically request UTC.",
		visitorNow.Format("2006-01-02 15:04:05"), visitorNow.Weekday().String(), visitorTZ, visitorTZ))
	if ticket != nil && ticket.UserId > 0 {
		parts = append(parts, fmt.Sprintf("- The user is signed in (user_id=%d). Use `get_user_profile`, `get_user_usage_logs`, `get_user_tokens`, `get_user_fine_tuning_jobs`, `get_user_topups_and_redemptions`, and `get_user_tickets` to investigate their account accurately.", ticket.UserId))
	} else {
		parts = append(parts, "- The user is currently a guest (not signed in), so account-specific tools are unavailable. You can still inspect `get_models_and_pricing`, `get_free_models`, `get_platform_status`, and `get_current_time`.")
	}
	if LiveSupportWebSearchEnabled() {
		parts = append(parts, "- `web_search` is enabled: use it whenever you need up-to-date public web info, external API docs, or recent releases.")
	}
	return strings.Join(parts, "\n")
}

func quotaToUSD(q int64) float64 {
	unit := common.QuotaPerUnit
	if unit <= 0 {
		unit = 500000
	}
	return float64(q) / unit
}

func clampPageAndSize(page, pageSize, defaultSize, maxSize int) (int, int) {
	if page < 1 {
		page = 1
	}
	if pageSize <= 0 {
		pageSize = defaultSize
	}
	if pageSize > maxSize {
		pageSize = maxSize
	}
	return page, pageSize
}

func mustJSONString(v any) string {
	b, err := common.Marshal(v)
	if err != nil {
		return fmt.Sprintf(`{"error":%q}`, err.Error())
	}
	return string(b)
}

// ExecuteLiveSupportTool runs one tool call of the live support assistant.
func ExecuteLiveSupportTool(ticket *model.Ticket, name string, arguments string) string {
	switch name {
	case "web_search":
		if !LiveSupportWebSearchEnabled() {
			return "Web search is disabled."
		}
		var args struct {
			Query      string `json:"query"`
			MaxResults int    `json:"max_results"`
		}
		if err := common.UnmarshalJsonStr(arguments, &args); err != nil {
			return "Invalid arguments for web_search."
		}
		query := strings.TrimSpace(args.Query)
		if query == "" {
			return "Please provide a search query."
		}
		maxResults := args.MaxResults
		if maxResults <= 0 {
			maxResults = 5
		}
		if maxResults > 10 {
			maxResults = 10
		}
		hits, err := SearchOnline(query, maxResults)
		if err != nil {
			return fmt.Sprintf("The search failed: %v", err)
		}
		if len(hits) == 0 {
			return "No results found."
		}
		var sb strings.Builder
		sb.WriteString("Search results:\n")
		for index, hit := range hits {
			sb.WriteString(fmt.Sprintf("%d. %s\n%s\n%s\n", index+1, hit.Title, hit.URL, hit.Content))
		}
		return sb.String()

	case "get_current_time":
		visitorNow, visitorTZ := resolveVisitorTime(ticket)
		utcNow := time.Now().UTC()
		return fmt.Sprintf("Visitor Local Time: %s, Date: %s, Year: %d, Day: %s, Timezone: %s | UTC Time: %s, Unix: %d",
			visitorNow.Format("15:04:05"), visitorNow.Format("2006-01-02"), visitorNow.Year(), visitorNow.Weekday().String(), visitorTZ, utcNow.Format("15:04:05 UTC"), utcNow.Unix())

	case "get_user_profile":
		if ticket == nil || ticket.UserId <= 0 {
			return "Guest session (not signed in). Ask the user to log in or provide details."
		}
		user, err := model.GetUserById(ticket.UserId, true)
		if err != nil || user == nil {
			return "Could not load user profile."
		}
		subs, _ := model.GetAllActiveUserSubscriptions(user.Id)
		subList := make([]map[string]any, 0, len(subs))
		for _, s := range subs {
			if s.Subscription == nil {
				continue
			}
			planTitle := ""
			planGroup := ""
			if plan, pErr := model.GetSubscriptionPlanById(s.Subscription.PlanId); pErr == nil && plan != nil {
				planTitle = plan.Title
				planGroup = plan.UpgradeGroup
			}
			subList = append(subList, map[string]any{
				"plan_id":      s.Subscription.PlanId,
				"plan_title":   planTitle,
				"group":        planGroup,
				"amount_used":  quotaToUSD(s.Subscription.AmountUsed),
				"amount_total": quotaToUSD(s.Subscription.AmountTotal),
				"end_time":     s.Subscription.EndTime,
				"status":       s.Subscription.Status,
			})
		}
		return mustJSONString(map[string]any{
			"user_id":                user.Id,
			"username":               user.Username,
			"display_name":           user.DisplayName,
			"email":                  user.Email,
			"group":                  user.Group,
			"status":                 user.Status,
			"paid_balance_usd":       fmt.Sprintf("%.4f", quotaToUSD(int64(user.Quota))),
			"paid_used_usd":          fmt.Sprintf("%.4f", quotaToUSD(int64(user.UsedQuota))),
			"referral_balance_usd":   fmt.Sprintf("%.4f", quotaToUSD(user.ReferralDisplay)),
			"referral_used_usd":      fmt.Sprintf("%.4f", quotaToUSD(user.ReferralUsedDisplay)),
			"total_balance_usd":      fmt.Sprintf("%.4f", quotaToUSD(int64(user.Quota)+user.ReferralDisplay)),
			"total_used_usd":         fmt.Sprintf("%.4f", quotaToUSD(int64(user.UsedQuota)+user.ReferralUsedDisplay)),
			"request_count":          user.RequestCount,
			"aff_count":              user.AffCount,
			"aff_quota_usd":          fmt.Sprintf("%.4f", quotaToUSD(int64(user.AffQuota))),
			"active_subscriptions":   subList,
		})

	case "get_user_usage_logs":
		if ticket == nil || ticket.UserId <= 0 {
			return "Guest session (not signed in)."
		}
		var args struct {
			Page      int    `json:"page"`
			PageSize  int    `json:"page_size"`
			ModelName string `json:"model_name"`
			LogType   int    `json:"log_type"`
		}
		_ = common.UnmarshalJsonStr(arguments, &args)
		page, pageSize := clampPageAndSize(args.Page, args.PageSize, 15, 25)
		startIdx := (page - 1) * pageSize
		logs, total, err := model.GetUserLogs(ticket.UserId, args.LogType, 0, 0, strings.TrimSpace(args.ModelName), "", startIdx, pageSize, "", "", "")
		if err != nil {
			return fmt.Sprintf("Failed to query usage logs: %v", err)
		}
		items := make([]map[string]any, 0, len(logs))
		for _, l := range logs {
			items = append(items, map[string]any{
				"id":                l.Id,
				"created_at":        time.Unix(l.CreatedAt, 0).UTC().Format(time.RFC3339),
				"type":              l.Type,
				"model_name":        l.ModelName,
				"cost_usd":          fmt.Sprintf("%.6f", quotaToUSD(int64(l.Quota))),
				"prompt_tokens":     l.PromptTokens,
				"completion_tokens": l.CompletionTokens,
				"use_time_sec":      l.UseTime,
				"group":             l.Group,
				"token_name":        l.TokenName,
				"content":           l.Content,
			})
		}
		return mustJSONString(map[string]any{
			"page":      page,
			"page_size": pageSize,
			"total":     total,
			"items":     items,
		})

	case "get_user_tokens":
		if ticket == nil || ticket.UserId <= 0 {
			return "Guest session (not signed in)."
		}
		var args struct {
			Page     int `json:"page"`
			PageSize int `json:"page_size"`
		}
		_ = common.UnmarshalJsonStr(arguments, &args)
		page, pageSize := clampPageAndSize(args.Page, args.PageSize, 15, 25)
		tokens, err := model.GetAllUserTokens(ticket.UserId, (page-1)*pageSize, pageSize)
		if err != nil {
			return fmt.Sprintf("Failed to load API keys: %v", err)
		}
		items := make([]map[string]any, 0, len(tokens))
		for _, tok := range tokens {
			masked := "sk-***"
			if len(tok.Key) >= 6 {
				masked = "sk-" + tok.Key[:3] + "..." + tok.Key[len(tok.Key)-3:]
			}
			items = append(items, map[string]any{
				"id":              tok.Id,
				"name":            tok.Name,
				"masked_key":      masked,
				"status":          tok.Status,
				"group":           tok.Group,
				"unlimited_quota": tok.UnlimitedQuota,
				"remain_usd":      fmt.Sprintf("%.4f", quotaToUSD(int64(tok.RemainQuota))),
				"used_usd":        fmt.Sprintf("%.4f", quotaToUSD(int64(tok.UsedQuota))),
				"expired_time":    tok.ExpiredTime,
				"model_limits":    tok.ModelLimits,
			})
		}
		return mustJSONString(map[string]any{
			"page":      page,
			"page_size": pageSize,
			"items":     items,
		})

	case "get_user_fine_tuning_jobs":
		if ticket == nil || ticket.UserId <= 0 {
			return "Guest session (not signed in)."
		}
		var args struct {
			Page     int `json:"page"`
			PageSize int `json:"page_size"`
		}
		_ = common.UnmarshalJsonStr(arguments, &args)
		page, pageSize := clampPageAndSize(args.Page, args.PageSize, 10, 25)
		allJobs, err := model.ListUserFineTuningJobs(ticket.UserId, 200)
		if err != nil {
			return fmt.Sprintf("Failed to load fine-tuning jobs: %v", err)
		}
		total := len(allJobs)
		start := (page - 1) * pageSize
		if start > total {
			start = total
		}
		end := start + pageSize
		if end > total {
			end = total
		}
		items := make([]map[string]any, 0, end-start)
		for _, j := range allJobs[start:end] {
			items = append(items, map[string]any{
				"job_id":             j.JobID,
				"base_model":         j.Model,
				"fine_tuned_model":   j.FineTunedModel,
				"task_type":          j.TaskType,
				"method":             j.Method,
				"quantization":       j.Quantization,
				"gpu":                j.GPU,
				"status":             j.Status,
				"progress":           j.Progress,
				"trained_tokens":     j.TrainedTokens,
				"estimated_cost_usd": j.EstimatedCostUSD,
				"billed_usd":         fmt.Sprintf("%.4f", quotaToUSD(j.BilledQuota)),
				"serving_status":     j.ServingStatus,
				"error":              j.Error,
				"created_at":         time.Unix(j.CreatedAt, 0).UTC().Format(time.RFC3339),
			})
		}
		return mustJSONString(map[string]any{
			"page":      page,
			"page_size": pageSize,
			"total":     total,
			"items":     items,
		})

	case "get_user_tickets":
		if ticket == nil || ticket.UserId <= 0 {
			return "Guest session (not signed in)."
		}
		var args struct {
			Page     int `json:"page"`
			PageSize int `json:"page_size"`
		}
		_ = common.UnmarshalJsonStr(arguments, &args)
		page, pageSize := clampPageAndSize(args.Page, args.PageSize, 10, 20)
		tickets, total, err := model.GetUserTickets(ticket.UserId, page, pageSize, "", "")
		if err != nil {
			return fmt.Sprintf("Failed to load tickets: %v", err)
		}
		items := make([]map[string]any, 0, len(tickets))
		for _, tk := range tickets {
			items = append(items, map[string]any{
				"id":         tk.Id,
				"title":      tk.Title,
				"category":   tk.Category,
				"priority":   tk.Priority,
				"status":     tk.Status,
				"created_at": time.Unix(tk.CreatedAt, 0).UTC().Format(time.RFC3339),
				"updated_at": time.Unix(tk.UpdatedAt, 0).UTC().Format(time.RFC3339),
			})
		}
		return mustJSONString(map[string]any{
			"page":      page,
			"page_size": pageSize,
			"total":     total,
			"items":     items,
		})

	case "get_user_topups_and_redemptions":
		if ticket == nil || ticket.UserId <= 0 {
			return "Guest session (not signed in)."
		}
		var args struct {
			Page     int `json:"page"`
			PageSize int `json:"page_size"`
		}
		_ = common.UnmarshalJsonStr(arguments, &args)
		page, pageSize := clampPageAndSize(args.Page, args.PageSize, 15, 25)
		topups, total, err := model.GetUserTopUps(ticket.UserId, &common.PageInfo{Page: page, PageSize: pageSize})
		if err != nil {
			return fmt.Sprintf("Failed to load top-up orders: %v", err)
		}
		items := make([]map[string]any, 0, len(topups))
		for _, tp := range topups {
			items = append(items, map[string]any{
				"id":             tp.Id,
				"trade_no":       tp.TradeNo,
				"amount":         tp.Amount,
				"money":          tp.Money,
				"payment_method": tp.PaymentMethod,
				"status":         tp.Status,
				"create_time":    time.Unix(tp.CreateTime, 0).UTC().Format(time.RFC3339),
			})
		}
		return mustJSONString(map[string]any{
			"page":      page,
			"page_size": pageSize,
			"total":     total,
			"items":     items,
		})

	case "get_models_and_pricing", "get_all_models":
		var args struct {
			Search   string `json:"search"`
			OnlyFree bool   `json:"only_free"`
			Page     int    `json:"page"`
			PageSize int    `json:"page_size"`
		}
		_ = common.UnmarshalJsonStr(arguments, &args)
		page, pageSize := clampPageAndSize(args.Page, args.PageSize, 25, 50)
		searchLow := strings.ToLower(strings.TrimSpace(args.Search))
		pricingList := model.GetPricing()
		filtered := make([]model.Pricing, 0, len(pricingList))
		for _, p := range pricingList {
			if args.OnlyFree && !(p.ModelPrice == 0 && p.ModelRatio == 0) {
				continue
			}
			if searchLow != "" {
				hay := strings.ToLower(p.ModelName + " " + p.DisplayName + " " + p.OwnerBy + " " + p.Tags)
				if !strings.Contains(hay, searchLow) {
					continue
				}
			}
			filtered = append(filtered, p)
		}
		total := len(filtered)
		start := (page - 1) * pageSize
		if start > total {
			start = total
		}
		end := start + pageSize
		if end > total {
			end = total
		}
		items := make([]map[string]any, 0, end-start)
		for _, p := range filtered[start:end] {
			entry := map[string]any{
				"model_name":   p.ModelName,
				"display_name": p.DisplayName,
				"owner":        p.OwnerBy,
				"groups":       p.EnableGroup,
				"tags":         p.Tags,
			}
			if p.QuotaType == 1 {
				entry["pricing"] = fmt.Sprintf("$%.4f / call", p.ModelPrice)
			} else {
				entry["pricing"] = fmt.Sprintf("input_ratio=%.4f, completion_ratio=%.2f", p.ModelRatio, p.CompletionRatio)
			}
			items = append(items, entry)
		}
		return mustJSONString(map[string]any{
			"page":      page,
			"page_size": pageSize,
			"total":     total,
			"items":     items,
		})

	case "get_free_models":
		pricingList := model.GetPricing()
		var freeModels []string
		for _, p := range pricingList {
			if p.ModelPrice == 0 && p.ModelRatio == 0 {
				if p.DisplayName != "" {
					freeModels = append(freeModels, fmt.Sprintf("%s (%s)", p.DisplayName, p.ModelName))
				} else {
					freeModels = append(freeModels, p.ModelName)
				}
			}
		}
		if len(freeModels) == 0 {
			return "No free models found."
		}
		return "Free Models (Price 0):\n- " + strings.Join(freeModels, "\n- ")

	case "get_platform_status":
		var enabledChannels int64
		_ = model.DB.Model(&model.Channel{}).Where("status = ?", common.ChannelStatusEnabled).Count(&enabledChannels)
		var plans []model.SubscriptionPlan
		_ = model.DB.Where("enabled = ?", true).Order("sort_order asc, id asc").Find(&plans)
		planList := make([]map[string]any, 0, len(plans))
		for _, p := range plans {
			planList = append(planList, map[string]any{
				"id":           p.Id,
				"title":        p.Title,
				"subtitle":     p.Subtitle,
				"price_amount": p.PriceAmount,
				"currency":     p.Currency,
				"duration_unit": p.DurationUnit,
				"duration_val": p.DurationValue,
				"upgrade_group": p.UpgradeGroup,
			})
		}
		pg := operation_setting.GetPlaygroundSetting()
		return mustJSONString(map[string]any{
			"system_name":          common.SystemName,
			"enabled_channels":     enabledChannels,
			"total_models":         len(model.GetPricing()),
			"studio_enabled":       pg != nil && pg.StudioEnabled,
			"web_search_enabled":   LiveSupportWebSearchEnabled(),
			"fine_tuning_enabled":  IsFineTuningEnabled(),
			"subscription_plans":   planList,
		})

	default:
		return "Unknown tool: " + name
	}
}
