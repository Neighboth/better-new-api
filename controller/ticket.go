package controller

import (
	"context"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/service"
	"github.com/QuantumNous/new-api/setting/operation_setting"
	"github.com/gin-gonic/gin"
)

var ticketCreationLimitStore = struct {
	sync.Mutex
	dailyCounts   map[string]int64
	lastCreatedAt map[string]int64
}{dailyCounts: make(map[string]int64), lastCreatedAt: make(map[string]int64)}

var ticketCreationMu sync.Mutex

func resetTicketCreationLimitStoreForTest() {
	ticketCreationLimitStore.Lock()
	ticketCreationLimitStore.dailyCounts = make(map[string]int64)
	ticketCreationLimitStore.lastCreatedAt = make(map[string]int64)
	ticketCreationLimitStore.Unlock()
}

func ticketCreationUTCDateWindow(now time.Time) (dayKey string, dayStartUnix int64, ttl time.Duration) {
	u := now.UTC()
	dayStart := time.Date(u.Year(), u.Month(), u.Day(), 0, 0, 0, 0, time.UTC)
	nextDay := dayStart.Add(24 * time.Hour)
	return dayStart.Format("2006-01-02"), dayStart.Unix(), nextDay.Sub(now) + time.Minute
}

func liveSupportDisabledBlocked(c *gin.Context) bool {
	if operation_setting.IsLiveSupportEnabled() {
		return false
	}
	c.JSON(http.StatusForbidden, gin.H{
		"success": false,
		"code":    "LIVE_SUPPORT_DISABLED",
		"message": "Live support is disabled.",
	})
	return true
}

func ticketCreationRateLimitBlocked(c *gin.Context, userID int, isGuest bool, clientIP string) bool {
	now := time.Now()
	dayKey, dayStartUnix, _ := ticketCreationUTCDateWindow(now)
	dailyLimit := operation_setting.GetAuthenticatedDailyCreateLimit()
	subject := fmt.Sprintf("user:%d", userID)
	var dbCount int64
	var err error
	if isGuest {
		dailyLimit = operation_setting.GetGuestDailyCreateLimit()
		subject = "guest:" + clientIP
		if clientIP != "" && dailyLimit > 0 {
			dbCount, err = model.CountGuestTicketsCreatedSinceByIP(clientIP, dayStartUnix)
		}
	} else if dailyLimit > 0 {
		dbCount, err = model.CountUserTicketsCreatedSince(userID, dayStartUnix)
	}
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"success": false, "message": "Unable to verify ticket creation limits"})
		return true
	}

	if dailyLimit > 0 && (!isGuest || clientIP != "") {
		storeKey := dayKey + ":" + subject
		count := dbCount
		ticketCreationLimitStore.Lock()
		if ticketCreationLimitStore.dailyCounts[storeKey] > count {
			count = ticketCreationLimitStore.dailyCounts[storeKey]
		}
		ticketCreationLimitStore.Unlock()
		if common.RedisEnabled && common.RDB != nil {
			redisKey := fmt.Sprintf("ticket:create:daily:%s:%s", dayKey, subject)
			if redisCount, redisErr := common.RDB.Get(c.Request.Context(), redisKey).Int64(); redisErr == nil && redisCount > count {
				count = redisCount
			}
		}
		if count >= int64(dailyLimit) {
			code := "TICKET_AUTHENTICATED_DAILY_LIMIT"
			message := "Daily ticket creation limit reached. Please try again tomorrow."
			if isGuest {
				code = "TICKET_GUEST_DAILY_LIMIT"
				message = "Daily guest ticket creation limit reached for your IP address. Please try again tomorrow."
			}
			c.JSON(http.StatusTooManyRequests, gin.H{"success": false, "code": code, "message": message})
			return true
		}
	}

	cooldownSeconds := int64(operation_setting.GetCreateCooldownSeconds())
	if cooldownSeconds == 0 || clientIP == "" {
		return false
	}
	lastCreatedAt, err := model.GetLastTicketCreatedAtByIP(clientIP)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"success": false, "message": "Unable to verify ticket creation limits"})
		return true
	}
	ticketCreationLimitStore.Lock()
	if cached := ticketCreationLimitStore.lastCreatedAt[clientIP]; cached > lastCreatedAt {
		lastCreatedAt = cached
	}
	ticketCreationLimitStore.Unlock()
	if common.RedisEnabled && common.RDB != nil {
		if redisLast, redisErr := common.RDB.Get(c.Request.Context(), "ticket:create:last:"+clientIP).Int64(); redisErr == nil && redisLast > lastCreatedAt {
			lastCreatedAt = redisLast
		}
	}
	cutoff := now.Unix() - cooldownSeconds
	if lastCreatedAt > 0 && lastCreatedAt >= cutoff {
		c.JSON(http.StatusTooManyRequests, gin.H{
			"success": false,
			"code":    "TICKET_CREATE_COOLDOWN",
			"message": "Please wait before creating another support ticket.",
		})
		return true
	}
	return false
}

func recordTicketCreation(ctx context.Context, userID int, isGuest bool, clientIP string, now time.Time) {
	dayKey, _, ttl := ticketCreationUTCDateWindow(now)
	subject := fmt.Sprintf("user:%d", userID)
	if isGuest {
		subject = "guest:" + clientIP
	}
	if !isGuest || clientIP != "" {
		storeKey := dayKey + ":" + subject
		ticketCreationLimitStore.Lock()
		if len(ticketCreationLimitStore.dailyCounts) > 10000 {
			prefix := dayKey + ":"
			for key := range ticketCreationLimitStore.dailyCounts {
				if !strings.HasPrefix(key, prefix) {
					delete(ticketCreationLimitStore.dailyCounts, key)
				}
			}
		}
		ticketCreationLimitStore.dailyCounts[storeKey]++
		ticketCreationLimitStore.Unlock()
		if common.RedisEnabled && common.RDB != nil {
			redisKey := fmt.Sprintf("ticket:create:daily:%s:%s", dayKey, subject)
			if count, err := common.RDB.Incr(ctx, redisKey).Result(); err == nil && count == 1 {
				_ = common.RDB.Expire(ctx, redisKey, ttl).Err()
			}
		}
	}
	if clientIP == "" {
		return
	}
	ticketCreationLimitStore.Lock()
	ticketCreationLimitStore.lastCreatedAt[clientIP] = now.Unix()
	ticketCreationLimitStore.Unlock()
	if common.RedisEnabled && common.RDB != nil {
		_ = common.RDB.Set(ctx, "ticket:create:last:"+clientIP, now.Unix(), 24*time.Hour).Err()
	}
}

func captureTicketClientTimezone(c *gin.Context, ticketId int) {
	if c == nil || ticketId <= 0 {
		return
	}
	tz := strings.TrimSpace(c.GetHeader("X-Client-Timezone"))
	offStr := strings.TrimSpace(c.GetHeader("X-Client-Tz-Offset"))
	offsetMin := 0
	hasOffset := false
	if offStr != "" {
		if parsed, err := strconv.Atoi(offStr); err == nil && parsed >= -840 && parsed <= 840 {
			offsetMin = parsed
			hasOffset = true
		}
	}
	if tz != "" || hasOffset {
		service.GlobalTicketHub.SetTicketTimezone(ticketId, tz, offsetMin, hasOffset)
	}
}

// restrictedLiveSupportBlocked stops banned or suspended accounts from using
// live support while still allowing them to open a regular appeal ticket.
func restrictedLiveSupportBlocked(c *gin.Context) bool {
	userId := c.GetInt("id")
	if userId <= 0 {
		return false
	}
	user, err := model.GetUserById(userId, false)
	if err != nil || user == nil || !common.IsUserRestrictedStatus(user.Status) {
		return false
	}
	c.JSON(http.StatusForbidden, gin.H{
		"success": false,
		"code":    "AUTH_USER_RESTRICTED",
		"message": "Live support is not available for restricted accounts.",
	})
	return true
}

// guestContactAllowed applies the administrator's email domain whitelist to
// anonymous live-support contacts. Phone numbers always bypass the whitelist.
func guestContactAllowed(contact string) bool {
	if !common.EmailDomainRestrictionEnabled {
		return true
	}
	if !strings.Contains(contact, "@") {
		return true
	}
	parts := strings.Split(contact, "@")
	if len(parts) != 2 || strings.TrimSpace(parts[0]) == "" {
		return false
	}
	domain := strings.ToLower(strings.TrimSpace(parts[1]))
	for _, allowed := range common.EmailDomainWhitelist {
		if strings.ToLower(strings.TrimSpace(allowed)) == domain {
			return true
		}
	}
	return false
}

func GetTicketConfig(c *gin.Context) {
	setting := operation_setting.GetTicketSetting()
	c.JSON(http.StatusOK, gin.H{
		"success": true,
		"data": gin.H{
			"enabled":                          setting.Enabled,
			"live_support_enabled":             setting.LiveSupportEnabled,
			"notify_admin_on_new_ticket":       setting.NotifyAdminOnNewTicket,
			"notify_user_on_reply":             setting.NotifyUserOnReply,
			"media_max_global_gb":              setting.MediaMaxGlobalGB,
			"media_max_per_ticket_mb":          setting.MediaMaxPerTicketMB,
			"guest_daily_create_limit":         operation_setting.GetGuestDailyCreateLimit(),
			"authenticated_daily_create_limit": operation_setting.GetAuthenticatedDailyCreateLimit(),
			"create_cooldown_seconds":          operation_setting.GetCreateCooldownSeconds(),
		},
	})
}

func GetUserTickets(c *gin.Context) {
	if !operation_setting.IsTicketEnabled() {
		c.JSON(http.StatusForbidden, gin.H{
			"success": false,
			"message": "Ticket system is disabled",
		})
		return
	}

	userId := c.GetInt("id")
	if userId == 0 {
		c.JSON(http.StatusOK, gin.H{
			"success": true,
			"data": gin.H{
				"items": []*model.Ticket{},
				"total": int64(0),
			},
		})
		return
	}
	page, _ := strconv.Atoi(c.DefaultQuery("page", "1"))
	pageSize, _ := strconv.Atoi(c.DefaultQuery("page_size", "20"))
	status := c.Query("status")
	search := c.Query("search")

	tickets, total, err := model.GetUserTickets(userId, page, pageSize, status, search, c.Query("live_support") == "true")
	if err != nil {
		c.JSON(http.StatusOK, gin.H{
			"success": false,
			"message": err.Error(),
		})
		return
	}

	c.JSON(http.StatusOK, gin.H{
		"success": true,
		"data": gin.H{
			"items": tickets,
			"total": total,
		},
	})
}

type CreateTicketRequest struct {
	Title       string `json:"title"`
	Category    string `json:"category"`
	Priority    string `json:"priority"`
	Content     string `json:"content"`
	Attachments string `json:"attachments"`
	LiveSupport bool   `json:"live_support"`
	DeferAI     bool   `json:"defer_ai"`
}

func CreateTicket(c *gin.Context) {
	if !operation_setting.IsTicketEnabled() {
		c.JSON(http.StatusForbidden, gin.H{
			"success": false,
			"message": "Ticket system is disabled",
		})
		return
	}

	userId := c.GetInt("id")
	var req CreateTicketRequest
	if err := common.DecodeJson(c.Request.Body, &req); err != nil {
		c.JSON(http.StatusOK, gin.H{
			"success": false,
			"message": "Invalid request payload",
		})
		return
	}

	req.Title = strings.TrimSpace(req.Title)
	req.Content = strings.TrimSpace(req.Content)

	clientIP := model.NormalizeBannedIP(c.ClientIP())
	if req.LiveSupport {
		if liveSupportDisabledBlocked(c) {
			return
		}
		if restrictedLiveSupportBlocked(c) {
			return
		}
	}

	if req.Title == "" {
		c.JSON(http.StatusOK, gin.H{
			"success": false,
			"message": "Title cannot be empty",
		})
		return
	}
	if req.Content == "" && strings.TrimSpace(req.Attachments) == "" && !req.DeferAI {
		c.JSON(http.StatusOK, gin.H{
			"success": false,
			"message": "Message content cannot be empty",
		})
		return
	}
	ticketCreationMu.Lock()
	if ticketCreationRateLimitBlocked(c, userId, false, clientIP) {
		ticketCreationMu.Unlock()
		return
	}

	ticket := &model.Ticket{
		UserId:        userId,
		Title:         req.Title,
		Category:      req.Category,
		Priority:      req.Priority,
		IsLiveSupport: req.LiveSupport,
		ClientIP:      clientIP,
	}

	if err := model.CreateTicket(ticket, req.Content, req.Attachments); err != nil {
		ticketCreationMu.Unlock()
		c.JSON(http.StatusOK, gin.H{
			"success": false,
			"message": err.Error(),
		})
		return
	}
	recordTicketCreation(c.Request.Context(), userId, false, clientIP, time.Now())
	ticketCreationMu.Unlock()

	captureTicketClientTimezone(c, ticket.Id)

	loadedTicket, err := model.GetTicketById(ticket.Id)
	if err == nil {
		ticket = loadedTicket
	}

	service.GlobalTicketHub.BroadcastToAdmins("new_ticket", ticket)
	service.NotifyAdminNewTicketEmail(ticket, req.Content)

	if ticket.IsLiveSupport && !req.DeferAI {
		// AI assists first unless human mode was connected
		if !ticket.HumanConnected {
			service.StartTicketAssistant(ticket.Id)
		}
	}

	c.JSON(http.StatusOK, gin.H{
		"success": true,
		"data":    ticket,
	})
}

func GetTicketDetail(c *gin.Context) {
	if !operation_setting.IsTicketEnabled() {
		c.JSON(http.StatusForbidden, gin.H{
			"success": false,
			"message": "Ticket system is disabled",
		})
		return
	}

	userId := c.GetInt("id")
	role := c.GetInt("role")
	ticketId, err := strconv.Atoi(c.Param("id"))
	if err != nil {
		c.JSON(http.StatusOK, gin.H{
			"success": false,
			"message": "Invalid ticket ID",
		})
		return
	}

	ticket, err := model.GetTicketById(ticketId)
	if err != nil {
		c.JSON(http.StatusOK, gin.H{
			"success": false,
			"message": "Ticket not found",
		})
		return
	}

	if role < common.RoleAdminUser && ticket.UserId != userId {
		c.JSON(http.StatusForbidden, gin.H{
			"success": false,
			"message": "Permission denied",
		})
		return
	}
	if ticket.UserId == userId {
		captureTicketClientTimezone(c, ticket.Id)
	}

	messages, err := model.GetTicketMessages(ticketId)
	if err != nil {
		c.JSON(http.StatusOK, gin.H{
			"success": false,
			"message": err.Error(),
		})
		return
	}

	detail := gin.H{
		"ticket":        ticket,
		"messages":      messages,
		"is_typing":     service.GlobalTicketHub.IsTicketTyping(ticket.Id),
		"tool_activity": service.GlobalTicketHub.GetTicketActivity(ticket.Id),
	}
	if role >= common.RoleAdminUser {
		detail["user_presence"] = service.GlobalTicketHub.GetUserPresence(ticket.Id)
	}
	c.JSON(http.StatusOK, gin.H{
		"success": true,
		"data":    detail,
	})
}

type AddTicketMessageRequest struct {
	Content     string `json:"content"`
	Attachments string `json:"attachments"`
}

func AddTicketMessage(c *gin.Context) {
	if !operation_setting.IsTicketEnabled() {
		c.JSON(http.StatusForbidden, gin.H{
			"success": false,
			"message": "Ticket system is disabled",
		})
		return
	}

	userId := c.GetInt("id")
	ticketId, err := strconv.Atoi(c.Param("id"))
	if err != nil {
		c.JSON(http.StatusOK, gin.H{
			"success": false,
			"message": "Invalid ticket ID",
		})
		return
	}

	ticket, err := model.GetTicketById(ticketId)
	if err != nil {
		c.JSON(http.StatusOK, gin.H{
			"success": false,
			"message": "Ticket not found",
		})
		return
	}

	// Replies made through the user's profile are always customer messages,
	// including when an administrator is viewing their own account.
	role := c.GetInt("role")
	isAdmin := strings.HasPrefix(c.FullPath(), "/api/admin/ticket") || strings.Contains(c.Request.URL.Path, "/admin/ticket")
	if !isAdmin && role >= common.RoleAdminUser && userId != ticket.UserId {
		isAdmin = true
	}
	if !isAdmin && ticket.UserId != userId {
		c.JSON(http.StatusForbidden, gin.H{
			"success": false,
			"message": "Permission denied",
		})
		return
	}

	if !isAdmin && ticket.IsLiveSupport {
		if liveSupportDisabledBlocked(c) {
			return
		}
		if restrictedLiveSupportBlocked(c) {
			return
		}
	}

	if ticket.Status == model.TicketStatusClosed && !isAdmin {
		c.JSON(http.StatusOK, gin.H{
			"success": false,
			"message": "Ticket is closed and cannot receive further replies",
		})
		return
	}

	var req AddTicketMessageRequest
	if err := common.DecodeJson(c.Request.Body, &req); err != nil {
		c.JSON(http.StatusOK, gin.H{
			"success": false,
			"message": "Invalid request payload",
		})
		return
	}

	req.Content = strings.TrimSpace(req.Content)
	req.Attachments = strings.TrimSpace(req.Attachments)
	if req.Content == "" && req.Attachments == "" {
		c.JSON(http.StatusOK, gin.H{
			"success": false,
			"message": "Content cannot be empty",
		})
		return
	}
	if !isAdmin {
		captureTicketClientTimezone(c, ticketId)
	}

	msg, err := model.AddTicketMessage(ticketId, userId, isAdmin, req.Content, req.Attachments)
	if err != nil {
		c.JSON(http.StatusOK, gin.H{
			"success": false,
			"message": err.Error(),
		})
		return
	}

	service.GlobalTicketHub.BroadcastToTicket(ticketId, "new_message", msg)

	if isAdmin {
		service.NotifyUserTicketReplyEmail(ticket, req.Content)
	} else {
		service.NotifyAdminNewTicketEmail(ticket, req.Content)

		if ticket.IsLiveSupport {
			// AI assists first unless human mode was connected
			if !ticket.HumanConnected {
				service.StartTicketAssistant(ticketId)
			}
		}
	}

	c.JSON(http.StatusOK, gin.H{
		"success": true,
		"data":    msg,
	})
}

func CloseTicket(c *gin.Context) {
	userId := c.GetInt("id")
	role := c.GetInt("role")
	ticketId, err := strconv.Atoi(c.Param("id"))
	if err != nil {
		c.JSON(http.StatusOK, gin.H{
			"success": false,
			"message": "Invalid ticket ID",
		})
		return
	}

	ticket, err := model.GetTicketById(ticketId)
	if err != nil {
		c.JSON(http.StatusOK, gin.H{
			"success": false,
			"message": "Ticket not found",
		})
		return
	}

	if role < common.RoleAdminUser && ticket.UserId != userId {
		c.JSON(http.StatusForbidden, gin.H{
			"success": false,
			"message": "Permission denied",
		})
		return
	}

	if err := model.UpdateTicketStatus(ticketId, model.TicketStatusClosed); err != nil {
		c.JSON(http.StatusOK, gin.H{
			"success": false,
			"message": err.Error(),
		})
		return
	}

	service.GlobalTicketHub.BroadcastToTicket(ticketId, "status_changed", map[string]any{
		"status": model.TicketStatusClosed,
	})
	c.JSON(http.StatusOK, gin.H{
		"success": true,
	})
}

func TicketWebSocket(c *gin.Context) {
	userId := c.GetInt("id")
	role := c.GetInt("role")

	// Authenticate WebSocket via HttpOnly refresh cookie or Authorization header
	// instead of accepting long-lived tokens in URL query parameters.
	if userId == 0 {
		if authHeader := strings.TrimSpace(c.GetHeader("Authorization")); strings.HasPrefix(strings.ToLower(authHeader), "bearer ") {
			bearer := strings.TrimSpace(authHeader[7:])
			if identity, internal, err := service.ParseDashboardAccessToken(bearer); internal && err == nil {
				if _, user, vErr := service.ValidateLoginSession(identity); vErr == nil && user != nil && user.Status == common.UserStatusEnabled {
					userId = user.Id
					role = user.Role
				}
			}
		}
	}
	if userId == 0 {
		if rawCookie, err := c.Cookie(service.RefreshCookieName); err == nil && rawCookie != "" {
			if identity, authErr := service.ValidateRefreshCredential(rawCookie); authErr == nil {
				if user, uErr := model.GetUserById(identity.UserID, false); uErr == nil && user != nil && user.Status == common.UserStatusEnabled {
					userId = user.Id
					role = user.Role
				}
			}
		}
	}

	if userId > 0 && role < common.RoleAdminUser {
		if ticketId, _ := strconv.Atoi(c.Query("ticket_id")); ticketId > 0 {
			if ticket, tErr := model.GetTicketById(ticketId); tErr == nil && ticket != nil && ticket.IsLiveSupport {
				if liveSupportDisabledBlocked(c) {
					return
				}
			}
		}
		if user, uErr := model.GetUserById(userId, false); uErr == nil && user != nil && common.IsUserRestrictedStatus(user.Status) {
			if ticketId, _ := strconv.Atoi(c.Query("ticket_id")); ticketId > 0 {
				if ticket, tErr := model.GetTicketById(ticketId); tErr == nil && ticket != nil && ticket.IsLiveSupport {
					c.JSON(http.StatusForbidden, gin.H{
						"success": false,
						"code":    "AUTH_USER_RESTRICTED",
						"message": "Live support is not available for restricted accounts.",
					})
					return
				}
			}
		}
	}

	if userId == 0 {
		c.JSON(http.StatusUnauthorized, gin.H{
			"success": false,
			"message": "Unauthorized",
		})
		return
	}

	service.HandleTicketWebSocket(c, userId, role)
}

// Admin handlers

func AdminGetAllTickets(c *gin.Context) {
	page, _ := strconv.Atoi(c.DefaultQuery("page", "1"))
	pageSize, _ := strconv.Atoi(c.DefaultQuery("page_size", "20"))
	status := c.Query("status")
	category := c.Query("category")
	priority := c.Query("priority")
	search := c.Query("search")

	tickets, total, err := model.GetAllTickets(page, pageSize, status, category, priority, search)
	if err != nil {
		c.JSON(http.StatusOK, gin.H{
			"success": false,
			"message": err.Error(),
		})
		return
	}

	c.JSON(http.StatusOK, gin.H{
		"success": true,
		"data": gin.H{
			"items": tickets,
			"total": total,
		},
	})
}

type AdminUpdateTicketRequest struct {
	Status   string `json:"status"`
	Priority string `json:"priority"`
}

func AdminUpdateTicket(c *gin.Context) {
	ticketId, err := strconv.Atoi(c.Param("id"))
	if err != nil {
		c.JSON(http.StatusOK, gin.H{
			"success": false,
			"message": "Invalid ticket ID",
		})
		return
	}

	var req AdminUpdateTicketRequest
	if err := common.DecodeJson(c.Request.Body, &req); err != nil {
		c.JSON(http.StatusOK, gin.H{
			"success": false,
			"message": "Invalid request payload",
		})
		return
	}

	if req.Status != "" {
		if err := model.UpdateTicketStatus(ticketId, req.Status); err != nil {
			c.JSON(http.StatusOK, gin.H{
				"success": false,
				"message": err.Error(),
			})
			return
		}
		service.GlobalTicketHub.BroadcastToTicket(ticketId, "status_changed", map[string]any{
			"status": req.Status,
		})
	}

	if req.Priority != "" {
		if err := model.UpdateTicketPriority(ticketId, req.Priority); err != nil {
			c.JSON(http.StatusOK, gin.H{
				"success": false,
				"message": err.Error(),
			})
			return
		}
	}

	c.JSON(http.StatusOK, gin.H{
		"success": true,
	})
}

func AdminDeleteTicket(c *gin.Context) {
	ticketId, err := strconv.Atoi(c.Param("id"))
	if err != nil {
		c.JSON(http.StatusOK, gin.H{
			"success": false,
			"message": "Invalid ticket ID",
		})
		return
	}

	if err := model.DeleteTicket(ticketId); err != nil {
		c.JSON(http.StatusOK, gin.H{
			"success": false,
			"message": err.Error(),
		})
		return
	}

	c.JSON(http.StatusOK, gin.H{
		"success": true,
	})
}

func DownloadTicketTranscript(c *gin.Context) {
	ticketId, err := strconv.Atoi(c.Param("id"))
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": "Invalid ticket ID"})
		return
	}
	userId := c.GetInt("id")
	userRole := c.GetInt("role")

	ticket, err := model.GetTicketById(ticketId)
	if err != nil {
		c.JSON(http.StatusNotFound, gin.H{"success": false, "message": "Ticket not found"})
		return
	}
	if userRole < common.RoleAdminUser && ticket.UserId != userId {
		c.JSON(http.StatusForbidden, gin.H{"success": false, "message": "Access denied"})
		return
	}
	messages, err := model.GetTicketMessages(ticketId)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"success": false, "message": err.Error()})
		return
	}
	transcript := model.GenerateTicketTranscript(ticket, messages)
	c.Header("Content-Disposition", fmt.Sprintf(`attachment; filename="ticket-%d-transcript.md"`, ticketId))
	c.Data(http.StatusOK, "text/markdown; charset=utf-8", []byte(transcript))
}

func AdminDeleteTicketPermanently(c *gin.Context) {
	ticketId, err := strconv.Atoi(c.Param("id"))
	if err != nil {
		c.JSON(http.StatusOK, gin.H{"success": false, "message": "Invalid ticket ID"})
		return
	}
	if err := model.DeleteTicketPermanently(ticketId); err != nil {
		c.JSON(http.StatusOK, gin.H{"success": false, "message": err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true})
}

type AdminBulkTicketIDsRequest struct {
	IDs    []int  `json:"ids"`
	Status string `json:"status,omitempty"`
}

func AdminBulkDeleteTickets(c *gin.Context) {
	var req AdminBulkTicketIDsRequest
	if err := common.DecodeJson(c.Request.Body, &req); err != nil || len(req.IDs) == 0 {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": "Invalid request payload"})
		return
	}
	if len(req.IDs) > 200 {
		req.IDs = req.IDs[:200]
	}
	deleted := 0
	seen := make(map[int]struct{}, len(req.IDs))
	for _, id := range req.IDs {
		if id <= 0 {
			continue
		}
		if _, dup := seen[id]; dup {
			continue
		}
		seen[id] = struct{}{}
		if err := model.DeleteTicket(id); err == nil {
			deleted++
		}
	}
	c.JSON(http.StatusOK, gin.H{
		"success": true,
		"data":    gin.H{"deleted": deleted},
	})
}

func AdminBulkUpdateTicketStatus(c *gin.Context) {
	var req AdminBulkTicketIDsRequest
	if err := common.DecodeJson(c.Request.Body, &req); err != nil || len(req.IDs) == 0 {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": "Invalid request payload"})
		return
	}
	status := strings.TrimSpace(req.Status)
	switch status {
	case model.TicketStatusOpen, model.TicketStatusAnswered, model.TicketStatusClosed:
	default:
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": "Invalid ticket status"})
		return
	}
	if len(req.IDs) > 200 {
		req.IDs = req.IDs[:200]
	}
	updated := 0
	seen := make(map[int]struct{}, len(req.IDs))
	for _, id := range req.IDs {
		if id <= 0 {
			continue
		}
		if _, dup := seen[id]; dup {
			continue
		}
		seen[id] = struct{}{}
		if err := model.UpdateTicketStatus(id, status); err != nil {
			continue
		}
		updated++
		service.GlobalTicketHub.BroadcastToTicket(id, "status_changed", map[string]any{
			"status": status,
		})
	}
	c.JSON(http.StatusOK, gin.H{
		"success": true,
		"data":    gin.H{"updated": updated},
	})
}

type CreateGuestTicketRequest struct {
	Contact string `json:"contact"`
	Content string `json:"content"`
}

func CreateGuestTicket(c *gin.Context) {
	if !operation_setting.IsTicketEnabled() {
		c.JSON(http.StatusForbidden, gin.H{"success": false, "message": "Ticket system is disabled"})
		return
	}
	if liveSupportDisabledBlocked(c) {
		return
	}
	var req CreateGuestTicketRequest
	if err := common.DecodeJson(c.Request.Body, &req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": "Invalid request payload"})
		return
	}
	req.Contact = strings.TrimSpace(req.Contact)
	req.Content = strings.TrimSpace(req.Content)
	if req.Contact == "" || req.Content == "" {
		c.JSON(http.StatusOK, gin.H{
			"success": false,
			"code":    "LIVE_SUPPORT_CONTACT_REQUIRED",
			"message": "Please enter your contact information and message",
		})
		return
	}
	if strings.ContainsAny(req.Contact, "<>\"'`;()\\") || (strings.Contains(req.Contact, "@") && !isSafeEmailAddress(req.Contact)) {
		c.JSON(http.StatusOK, gin.H{
			"success": false,
			"code":    "INVALID_CONTACT_FORMAT",
			"message": "Please enter a valid email address or phone number",
		})
		return
	}
	if !guestContactAllowed(req.Contact) {
		c.JSON(http.StatusOK, gin.H{
			"success": false,
			"code":    "EMAIL_DOMAIN_WHITELIST_LIVE_SUPPORT",
			"message": "The administrator has enabled the email domain whitelist, and this email address is not allowed. Use a whitelisted email address or a phone number.",
		})
		return
	}
	clientIP := model.NormalizeBannedIP(c.ClientIP())
	ticketCreationMu.Lock()
	if ticketCreationRateLimitBlocked(c, 0, true, clientIP) {
		ticketCreationMu.Unlock()
		return
	}
	ticket, err := model.CreateGuestTicket(req.Contact, req.Content, clientIP)
	if err != nil {
		ticketCreationMu.Unlock()
		c.JSON(http.StatusOK, gin.H{"success": false, "message": err.Error()})
		return
	}
	recordTicketCreation(c.Request.Context(), 0, true, clientIP, time.Now())
	ticketCreationMu.Unlock()
	captureTicketClientTimezone(c, ticket.Id)
	service.GlobalTicketHub.BroadcastToAdmins("new_ticket", ticket)
	service.NotifyAdminNewTicketEmail(ticket, req.Content)
	if !ticket.HumanConnected {
		service.StartTicketAssistant(ticket.Id)
	}
	c.JSON(http.StatusOK, gin.H{
		"success": true,
		"data":    ticket,
	})
}

func GetGuestTicket(c *gin.Context) {
	if !operation_setting.IsTicketEnabled() {
		c.JSON(http.StatusForbidden, gin.H{"success": false, "message": "Ticket system is disabled"})
		return
	}
	if liveSupportDisabledBlocked(c) {
		return
	}
	sessionKey := c.Param("sessionKey")
	if sessionKey == "" {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": "Missing session key"})
		return
	}
	ticket, err := model.GetTicketBySessionKey(sessionKey)
	if err != nil {
		c.JSON(http.StatusNotFound, gin.H{"success": false, "message": "Ticket not found"})
		return
	}
	captureTicketClientTimezone(c, ticket.Id)
	messages, _ := model.GetTicketMessages(ticket.Id)
	c.JSON(http.StatusOK, gin.H{
		"success": true,
		"data": gin.H{
			"ticket":        ticket,
			"messages":      messages,
			"is_typing":     service.GlobalTicketHub.IsTicketTyping(ticket.Id),
			"tool_activity": service.GlobalTicketHub.GetTicketActivity(ticket.Id),
		},
	})
}

type AddGuestMessageRequest struct {
	Content     string `json:"content"`
	Attachments string `json:"attachments"`
}

func AddGuestTicketMessage(c *gin.Context) {
	if !operation_setting.IsTicketEnabled() {
		c.JSON(http.StatusForbidden, gin.H{"success": false, "message": "Ticket system is disabled"})
		return
	}
	if liveSupportDisabledBlocked(c) {
		return
	}
	sessionKey := c.Param("sessionKey")
	if sessionKey == "" {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": "Missing session key"})
		return
	}
	var req AddGuestMessageRequest
	if err := common.DecodeJson(c.Request.Body, &req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": "Invalid request payload"})
		return
	}
	req.Content = strings.TrimSpace(req.Content)
	req.Attachments = strings.TrimSpace(req.Attachments)
	if req.Content == "" && req.Attachments == "" {
		c.JSON(http.StatusOK, gin.H{"success": false, "message": "Message content cannot be empty"})
		return
	}
	msg, err := model.AddGuestTicketMessage(sessionKey, req.Content, req.Attachments)
	if err != nil {
		c.JSON(http.StatusOK, gin.H{"success": false, "message": err.Error()})
		return
	}
	captureTicketClientTimezone(c, msg.TicketId)
	service.GlobalTicketHub.BroadcastToTicket(msg.TicketId, "new_message", msg)
	if ticket, tErr := model.GetTicketById(msg.TicketId); tErr == nil && ticket != nil && !ticket.HumanConnected {
		service.StartTicketAssistant(ticket.Id)
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "data": msg})
}

func DownloadGuestTicketTranscript(c *gin.Context) {
	if !operation_setting.IsTicketEnabled() {
		c.JSON(http.StatusForbidden, gin.H{"success": false, "message": "Ticket system is disabled"})
		return
	}
	if liveSupportDisabledBlocked(c) {
		return
	}
	sessionKey := c.Param("sessionKey")
	if sessionKey == "" {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": "Missing session key"})
		return
	}
	ticket, err := model.GetTicketBySessionKey(sessionKey)
	if err != nil {
		c.JSON(http.StatusNotFound, gin.H{"success": false, "message": "Ticket not found"})
		return
	}
	messages, err := model.GetTicketMessages(ticket.Id)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"success": false, "message": err.Error()})
		return
	}
	transcript := model.GenerateTicketTranscript(ticket, messages)
	c.Header("Content-Disposition", fmt.Sprintf(`attachment; filename="ticket-%d-transcript.md"`, ticket.Id))
	c.Data(http.StatusOK, "text/markdown; charset=utf-8", []byte(transcript))
}

func ClaimTicket(c *gin.Context) {
	userId := c.GetInt("id")
	role := c.GetInt("role")
	if role < common.RoleAdminUser {
		c.JSON(http.StatusForbidden, gin.H{
			"success": false,
			"message": "Permission denied",
		})
		return
	}
	ticketId, err := strconv.Atoi(c.Param("id"))
	if err != nil {
		c.JSON(http.StatusOK, gin.H{"success": false, "message": "Invalid ticket ID"})
		return
	}
	ticket, err := model.GetTicketById(ticketId)
	if err != nil {
		c.JSON(http.StatusOK, gin.H{"success": false, "message": "Ticket not found"})
		return
	}
	ticket.IsClaimed = true
	ticket.AssignedAdminId = userId
	if err := model.DB.Model(&model.Ticket{}).Where("id = ?", ticketId).Updates(map[string]any{
		"is_claimed":        true,
		"assigned_admin_id": userId,
		"updated_at":        common.GetTimestamp(),
	}).Error; err != nil {
		c.JSON(http.StatusOK, gin.H{"success": false, "message": err.Error()})
		return
	}
	service.GlobalTicketHub.BroadcastToTicket(ticketId, "ticket_claimed", ticket)
	c.JSON(http.StatusOK, gin.H{"success": true, "data": ticket})
}

func markTicketHumanConnected(c *gin.Context, ticket *model.Ticket) {
	if ticket == nil {
		c.JSON(http.StatusOK, gin.H{"success": false, "message": "Ticket not found"})
		return
	}
	// Connecting is idempotent. The widget, an admin double click and a retry
	// can all hit this endpoint for the same ticket; only the transition from
	// bot to human may append the join notice once.
	if ticket.HumanConnected {
		c.JSON(http.StatusOK, gin.H{"success": true, "data": ticket})
		return
	}
	result := model.DB.Model(&model.Ticket{}).
		Where("id = ? AND human_connected = ?", ticket.Id, false).
		Updates(map[string]any{
			"human_connected": true,
			"updated_at":      common.GetTimestamp(),
		})
	if result.Error != nil {
		c.JSON(http.StatusOK, gin.H{"success": false, "message": result.Error.Error()})
		return
	}
	if result.RowsAffected == 0 {
		// A concurrent request won the transition and already wrote the notice.
		if latest, err := model.GetTicketById(ticket.Id); err == nil && latest != nil {
			ticket = latest
		}
		c.JSON(http.StatusOK, gin.H{"success": true, "data": ticket})
		return
	}
	ticket.HumanConnected = true

	systemMsg, _ := model.AddSystemTicketMessage(ticket.Id, "You are now connected to human support. A support representative has joined the conversation.")
	if systemMsg != nil {
		service.GlobalTicketHub.BroadcastToTicket(ticket.Id, "new_message", systemMsg)
	}
	service.GlobalTicketHub.BroadcastToTicket(ticket.Id, "human_connected", ticket)

	c.JSON(http.StatusOK, gin.H{"success": true, "data": ticket})
}

// ensureGuestTicketContactVerified validates a Gmail guest contact before the
// live-support handoff when the administrator enabled Gmail recipient
// verification. No message is sent; only the optional RCPT TO mailbox check
// runs. Phone numbers and non-Gmail addresses pass untouched.
func ensureGuestTicketContactVerified(c *gin.Context, ticket *model.Ticket) bool {
	if ticket == nil {
		return true
	}
	contact := strings.TrimSpace(ticket.GuestContact)
	if contact == "" || !strings.Contains(contact, "@") {
		return true
	}
	if err := common.VerifyGmailRecipient(contact); err != nil {
		c.JSON(http.StatusOK, gin.H{
			"success": false,
			"code":    "GMAIL_RECIPIENT_UNVERIFIED",
			"message": "This Gmail address could not be verified. Please use a valid Gmail address or a phone number.",
		})
		return false
	}
	return true
}

func ConnectHumanGuest(c *gin.Context) {
	if !operation_setting.IsTicketEnabled() {
		c.JSON(http.StatusForbidden, gin.H{"success": false, "message": "Ticket system is disabled"})
		return
	}
	if liveSupportDisabledBlocked(c) {
		return
	}
	sessionKey := strings.TrimSpace(c.Param("sessionKey"))
	if sessionKey == "" {
		c.JSON(http.StatusOK, gin.H{"success": false, "message": "Missing session key"})
		return
	}
	ticket, err := model.GetTicketBySessionKey(sessionKey)
	if err != nil || ticket == nil {
		c.JSON(http.StatusOK, gin.H{"success": false, "message": "Ticket not found"})
		return
	}
	if !ensureGuestTicketContactVerified(c, ticket) {
		return
	}
	markTicketHumanConnected(c, ticket)
}

func ConnectHuman(c *gin.Context) {
	if !operation_setting.IsTicketEnabled() {
		c.JSON(http.StatusForbidden, gin.H{"success": false, "message": "Ticket system is disabled"})
		return
	}
	userId := c.GetInt("id")
	role := c.GetInt("role")
	rawID := strings.TrimSpace(c.Param("id"))
	ticketId, err := strconv.Atoi(rawID)
	if err != nil || ticketId <= 0 {
		// Support fallback only for unauthenticated guest callers or admins
		// so regular authenticated users cannot hijack another guest's session_key.
		if userId == 0 || role >= common.RoleAdminUser {
			if rawID != "" {
				if guestTicket, gErr := model.GetTicketBySessionKey(rawID); gErr == nil && guestTicket != nil {
					if role < common.RoleAdminUser && liveSupportDisabledBlocked(c) {
						return
					}
					if role < common.RoleAdminUser && !ensureGuestTicketContactVerified(c, guestTicket) {
						return
					}
					markTicketHumanConnected(c, guestTicket)
					return
				}
			}
		}
		var body struct {
			TicketID   int    `json:"ticket_id"`
			SessionKey string `json:"session_key"`
		}
		if decErr := common.DecodeJson(c.Request.Body, &body); decErr == nil {
			if body.SessionKey != "" && (userId == 0 || role >= common.RoleAdminUser) {
				if guestTicket, gErr := model.GetTicketBySessionKey(strings.TrimSpace(body.SessionKey)); gErr == nil && guestTicket != nil {
					if role < common.RoleAdminUser && liveSupportDisabledBlocked(c) {
						return
					}
					if role < common.RoleAdminUser && !ensureGuestTicketContactVerified(c, guestTicket) {
						return
					}
					markTicketHumanConnected(c, guestTicket)
					return
				}
			}
			if body.TicketID > 0 {
				ticketId = body.TicketID
				err = nil
			}
		}
	}
	if err != nil || ticketId <= 0 {
		c.JSON(http.StatusOK, gin.H{"success": false, "message": "Invalid ticket ID"})
		return
	}
	ticket, err := model.GetTicketById(ticketId)
	if err != nil {
		c.JSON(http.StatusOK, gin.H{"success": false, "message": "Ticket not found"})
		return
	}
	if role < common.RoleAdminUser {
		if ticket.IsLiveSupport && liveSupportDisabledBlocked(c) {
			return
		}
		if ticket.IsGuest || userId == 0 || ticket.UserId != userId {
			c.JSON(http.StatusForbidden, gin.H{"success": false, "message": "Permission denied"})
			return
		}
	}
	markTicketHumanConnected(c, ticket)
}

type RateTicketRequest struct {
	Rating int `json:"rating"`
}

func RateTicket(c *gin.Context) {
	ticketId, err := strconv.Atoi(c.Param("id"))
	if err != nil || ticketId <= 0 {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": "Invalid ticket ID"})
		return
	}
	var req RateTicketRequest
	if err := common.DecodeJson(c.Request.Body, &req); err != nil || req.Rating < 1 || req.Rating > 5 {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": "Rating must be between 1 and 5"})
		return
	}
	ticket, err := model.GetTicketById(ticketId)
	if err != nil || ticket == nil {
		c.JSON(http.StatusNotFound, gin.H{"success": false, "message": "Ticket not found"})
		return
	}
	userId := c.GetInt("id")
	role := c.GetInt("role")
	if role < common.RoleAdminUser && ticket.UserId != userId {
		c.JSON(http.StatusForbidden, gin.H{"success": false, "message": "Permission denied"})
		return
	}
	if err := model.UpdateTicketRating(ticketId, req.Rating); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"success": false, "message": err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "data": gin.H{"rating": req.Rating}})
}

func RateGuestTicket(c *gin.Context) {
	sessionKey := strings.TrimSpace(c.Param("sessionKey"))
	if sessionKey == "" {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": "Missing session key"})
		return
	}
	var req RateTicketRequest
	if err := common.DecodeJson(c.Request.Body, &req); err != nil || req.Rating < 1 || req.Rating > 5 {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": "Rating must be between 1 and 5"})
		return
	}
	ticket, err := model.GetTicketBySessionKey(sessionKey)
	if err != nil || ticket == nil {
		c.JSON(http.StatusNotFound, gin.H{"success": false, "message": "Ticket not found"})
		return
	}
	if err := model.UpdateTicketRating(ticket.Id, req.Rating); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"success": false, "message": err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "data": gin.H{"rating": req.Rating}})
}

type SetTicketTypingRequest struct {
	IsTyping bool `json:"is_typing"`
}

func SetTicketTyping(c *gin.Context) {
	if !operation_setting.IsTicketEnabled() {
		c.JSON(http.StatusForbidden, gin.H{"success": false, "message": "Ticket system is disabled"})
		return
	}
	role := c.GetInt("role")
	if role < common.RoleAdminUser {
		c.JSON(http.StatusForbidden, gin.H{"success": false, "message": "Permission denied"})
		return
	}
	ticketId, err := strconv.Atoi(c.Param("id"))
	if err != nil {
		c.JSON(http.StatusOK, gin.H{"success": false, "message": "Invalid ticket ID"})
		return
	}
	var req SetTicketTypingRequest
	if err := common.DecodeJson(c.Request.Body, &req); err != nil {
		c.JSON(http.StatusOK, gin.H{"success": false, "message": "Invalid request payload"})
		return
	}
	service.GlobalTicketHub.SetTicketTyping(ticketId, req.IsTyping)
	c.JSON(http.StatusOK, gin.H{"success": true})
}

type TicketPresenceRequest struct {
	Page             string                             `json:"page"`
	WidgetOpen       bool                               `json:"widget_open"`
	Draft            string                             `json:"draft"`
	Attachments      []service.TicketPresenceAttachment `json:"attachments"`
	AttachmentsCount int                                `json:"attachments_count"`
	IsTyping         bool                               `json:"is_typing"`
}

// SetTicketPresence records an authenticated visitor's current page, widget
// state and live draft for the admins viewing their live-support ticket.
func SetTicketPresence(c *gin.Context) {
	if !operation_setting.IsTicketEnabled() {
		c.JSON(http.StatusForbidden, gin.H{"success": false, "message": "Ticket system is disabled"})
		return
	}
	userId := c.GetInt("id")
	role := c.GetInt("role")
	ticketId, err := strconv.Atoi(c.Param("id"))
	if err != nil || ticketId <= 0 {
		c.JSON(http.StatusOK, gin.H{"success": false, "message": "Invalid ticket ID"})
		return
	}
	ticket, err := model.GetTicketById(ticketId)
	if err != nil || ticket == nil {
		c.JSON(http.StatusOK, gin.H{"success": false, "message": "Ticket not found"})
		return
	}
	if role < common.RoleAdminUser && ticket.UserId != userId {
		c.JSON(http.StatusForbidden, gin.H{"success": false, "message": "Permission denied"})
		return
	}
	var req TicketPresenceRequest
	if err := common.DecodeJson(c.Request.Body, &req); err != nil {
		c.JSON(http.StatusOK, gin.H{"success": false, "message": "Invalid request payload"})
		return
	}
	service.GlobalTicketHub.SetUserPresence(ticketId, req.Page, req.WidgetOpen, req.Draft, req.IsTyping, req.Attachments, req.AttachmentsCount)
	c.JSON(http.StatusOK, gin.H{"success": true})
}

// SetGuestTicketPresence is the unauthenticated live-support visitor variant.
func SetGuestTicketPresence(c *gin.Context) {
	if !operation_setting.IsTicketEnabled() {
		c.JSON(http.StatusForbidden, gin.H{"success": false, "message": "Ticket system is disabled"})
		return
	}
	if liveSupportDisabledBlocked(c) {
		return
	}
	sessionKey := strings.TrimSpace(c.Param("sessionKey"))
	if sessionKey == "" {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": "Missing session key"})
		return
	}
	ticket, err := model.GetTicketBySessionKey(sessionKey)
	if err != nil || ticket == nil {
		c.JSON(http.StatusNotFound, gin.H{"success": false, "message": "Ticket not found"})
		return
	}
	var req TicketPresenceRequest
	if err := common.DecodeJson(c.Request.Body, &req); err != nil {
		c.JSON(http.StatusOK, gin.H{"success": false, "message": "Invalid request payload"})
		return
	}
	service.GlobalTicketHub.SetUserPresence(ticket.Id, req.Page, req.WidgetOpen, req.Draft, req.IsTyping, req.Attachments, req.AttachmentsCount)
	c.JSON(http.StatusOK, gin.H{"success": true})
}
