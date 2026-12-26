package service

import (
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/logger"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/setting/operation_setting"
	"github.com/gin-gonic/gin"
	"github.com/gorilla/websocket"
)

var upgrader = websocket.Upgrader{
	ReadBufferSize:  1024,
	WriteBufferSize: 1024,
	CheckOrigin: func(r *http.Request) bool {
		return true
	},
}

type TicketClient struct {
	Hub      *TicketHub
	Conn     *websocket.Conn
	UserId   int
	Role     int
	Username string
	TicketId int
	Send     chan []byte
}

type TicketClientTimezone struct {
	IANA      string
	OffsetMin int // JS getTimezoneOffset(): UTC - local in minutes (e.g. UTC+3 => -180)
	HasOffset bool
}

// TicketPresenceAttachment is a pending draft attachment preview shared with
// the admin who is viewing the live-support ticket. Only a small thumbnail
// (data URL) for images/videos is kept in memory with the ephemeral presence.
type TicketPresenceAttachment struct {
	Name    string `json:"name,omitempty"`
	Kind    string `json:"kind,omitempty"`
	Size    int64  `json:"size,omitempty"`
	Preview string `json:"preview,omitempty"`
}

// TicketPresence is the ephemeral live-support presence of the user/visitor of
// a ticket: the page they are on, whether the widget is open and the draft text
// they are currently typing. It is intentionally kept in memory only and
// expires automatically when the client stops reporting.
type TicketPresence struct {
	Page             string                     `json:"page,omitempty"`
	WidgetOpen       bool                       `json:"widget_open"`
	Draft            string                     `json:"draft,omitempty"`
	Attachments      []TicketPresenceAttachment `json:"attachments,omitempty"`
	AttachmentsCount int                        `json:"attachments_count,omitempty"`
	IsTyping         bool                       `json:"is_typing"`
	UpdatedAt        int64                      `json:"updated_at,omitempty"`
}

type TicketHub struct {
	clients      map[*TicketClient]bool
	register     chan *TicketClient
	unregister   chan *TicketClient
	typing       map[int]time.Time
	activity     map[int]string
	timezones    map[int]TicketClientTimezone
	presence     map[int]TicketPresence
	presenceSeen map[int]time.Time
	mu           sync.RWMutex
}

var GlobalTicketHub = NewTicketHub()

const (
	liveSupportRetention       = 48 * time.Hour
	liveSupportCleanupInterval = 5 * time.Minute
)

func StartLiveSupportCleanupTask() {
	if !common.IsMasterNode {
		return
	}
	go func() {
		cleanupExpiredLiveSupportTickets()
		ticker := time.NewTicker(liveSupportCleanupInterval)
		defer ticker.Stop()
		for range ticker.C {
			cleanupExpiredLiveSupportTickets()
		}
	}()
}

func ArchiveAndDeleteLiveSupportTicket(ticketId int, reason string) error {
	ticket, err := model.GetTicketById(ticketId)
	if err != nil {
		return err
	}
	if !ticket.IsLiveSupport {
		return nil
	}
	messages, err := model.GetTicketMessages(ticketId)
	if err != nil {
		return err
	}
	transcript := model.GenerateTicketTranscript(ticket, messages)
	if err := model.DeleteTicket(ticketId); err != nil {
		return err
	}
	logger.LogInfo(nil, fmt.Sprintf("live_support_ticket_archived reason=%s\n%s", reason, transcript))
	return nil
}

func cleanupExpiredLiveSupportTickets() {
	cutoff := time.Now().Add(-liveSupportRetention).Unix()
	tickets, err := model.GetExpiredLiveSupportTickets(cutoff, 100)
	if err != nil {
		common.SysError("failed to find expired live support tickets: " + err.Error())
		return
	}
	for _, ticket := range tickets {
		messages, err := model.GetTicketMessages(ticket.Id)
		if err != nil {
			common.SysError(fmt.Sprintf("failed to read expired live support ticket %d: %v", ticket.Id, err))
			continue
		}
		transcript := model.GenerateTicketTranscript(ticket, messages)
		deleted, err := model.DeleteLiveSupportTicketIfInactive(ticket.Id, cutoff)
		if err != nil {
			common.SysError(fmt.Sprintf("failed to delete expired live support ticket %d: %v", ticket.Id, err))
			continue
		}
		if deleted {
			logger.LogInfo(nil, fmt.Sprintf("live_support_ticket_archived reason=inactive_48h\n%s", transcript))
		}
	}
}

func NewTicketHub() *TicketHub {
	hub := &TicketHub{
		clients:      make(map[*TicketClient]bool),
		register:     make(chan *TicketClient),
		unregister:   make(chan *TicketClient),
		typing:       make(map[int]time.Time),
		activity:     make(map[int]string),
		timezones:    make(map[int]TicketClientTimezone),
		presence:     make(map[int]TicketPresence),
		presenceSeen: make(map[int]time.Time),
	}
	go hub.run()
	return hub
}

func (h *TicketHub) SetTicketTimezone(ticketId int, iana string, offsetMin int, hasOffset bool) {
	if ticketId <= 0 || (iana == "" && !hasOffset) {
		return
	}
	h.mu.Lock()
	if h.timezones == nil {
		h.timezones = make(map[int]TicketClientTimezone)
	}
	h.timezones[ticketId] = TicketClientTimezone{
		IANA:      iana,
		OffsetMin: offsetMin,
		HasOffset: hasOffset,
	}
	h.mu.Unlock()
}

func (h *TicketHub) GetTicketTimezone(ticketId int) (TicketClientTimezone, bool) {
	if ticketId <= 0 {
		return TicketClientTimezone{}, false
	}
	h.mu.RLock()
	defer h.mu.RUnlock()
	tz, ok := h.timezones[ticketId]
	return tz, ok
}

const ticketTypingTTL = 90 * time.Second

const ticketPresenceTTL = 2 * time.Minute

func sanitizePresenceText(value string, maxRunes int) string {
	value = strings.TrimSpace(value)
	if value == "" || maxRunes <= 0 {
		return ""
	}
	var b strings.Builder
	count := 0
	for _, r := range value {
		if r == '\n' || r == '\t' {
			r = ' '
		}
		if r < 0x20 || r == 0x7f {
			continue
		}
		if count >= maxRunes {
			break
		}
		b.WriteRune(r)
		count++
	}
	return strings.TrimSpace(b.String())
}

const (
	ticketPresenceMaxAttachments  = 6
	ticketPresenceMaxPreviewChars = 96 << 10
	ticketPresenceMaxTotalPreview = 240 << 10
)

func sanitizePresenceAttachments(items []TicketPresenceAttachment) []TicketPresenceAttachment {
	if len(items) == 0 {
		return nil
	}
	out := make([]TicketPresenceAttachment, 0, min(len(items), ticketPresenceMaxAttachments))
	totalPreview := 0
	for _, item := range items {
		if len(out) >= ticketPresenceMaxAttachments {
			break
		}
		kind := strings.ToLower(strings.TrimSpace(item.Kind))
		if kind != "image" && kind != "video" && kind != "file" {
			kind = "file"
		}
		name := sanitizePresenceText(item.Name, 120)
		size := item.Size
		if size < 0 {
			size = 0
		}
		if size > 1<<40 {
			size = 1 << 40
		}
		preview := strings.TrimSpace(item.Preview)
		if kind == "image" || kind == "video" {
			if strings.HasPrefix(preview, "data:image/") &&
				len(preview) <= ticketPresenceMaxPreviewChars &&
				totalPreview+len(preview) <= ticketPresenceMaxTotalPreview &&
				!strings.ContainsAny(preview, "\r\n") {
				totalPreview += len(preview)
			} else {
				preview = ""
			}
		} else {
			preview = ""
		}
		out = append(out, TicketPresenceAttachment{Name: name, Kind: kind, Size: size, Preview: preview})
	}
	return out
}

// SetUserPresence records the visitor's current page, widget state, draft
// text and pending attachment previews, then broadcasts it to admins viewing
// this ticket.
func (h *TicketHub) SetUserPresence(ticketId int, page string, widgetOpen bool, draft string, isTyping bool, attachments []TicketPresenceAttachment, attachmentsCount int) {
	if ticketId <= 0 {
		return
	}
	cleanAttachments := sanitizePresenceAttachments(attachments)
	if len(cleanAttachments) > 0 {
		attachmentsCount = len(cleanAttachments)
	}
	if attachmentsCount < 0 {
		attachmentsCount = 0
	}
	if attachmentsCount > 99 {
		attachmentsCount = 99
	}
	presence := TicketPresence{
		Page:             sanitizePresenceText(page, 300),
		WidgetOpen:       widgetOpen,
		Draft:            sanitizePresenceText(draft, 500),
		Attachments:      cleanAttachments,
		AttachmentsCount: attachmentsCount,
		IsTyping:         (isTyping && sanitizePresenceText(draft, 500) != "") || attachmentsCount > 0,
		UpdatedAt:        time.Now().Unix(),
	}
	h.mu.Lock()
	if h.presence == nil {
		h.presence = make(map[int]TicketPresence)
	}
	if h.presenceSeen == nil {
		h.presenceSeen = make(map[int]time.Time)
	}
	h.presence[ticketId] = presence
	h.presenceSeen[ticketId] = time.Now().Add(ticketPresenceTTL)
	h.mu.Unlock()
	h.BroadcastToTicket(ticketId, "user_presence", presence)
}

// GetUserPresence returns the live presence of a ticket's visitor. Expired
// entries are reported as empty so stale drafts/pages are never shown.
func (h *TicketHub) GetUserPresence(ticketId int) TicketPresence {
	if ticketId <= 0 {
		return TicketPresence{}
	}
	h.mu.RLock()
	presence, ok := h.presence[ticketId]
	seen := h.presenceSeen[ticketId]
	h.mu.RUnlock()
	if !ok || (!seen.IsZero() && time.Now().After(seen)) {
		return TicketPresence{}
	}
	return presence
}

func (h *TicketHub) SetTicketTyping(ticketId int, isTyping bool) {
	if ticketId <= 0 {
		return
	}
	h.mu.Lock()
	if h.typing == nil {
		h.typing = make(map[int]time.Time)
	}
	if h.activity == nil {
		h.activity = make(map[int]string)
	}
	if isTyping {
		h.typing[ticketId] = time.Now().Add(ticketTypingTTL)
	} else {
		delete(h.typing, ticketId)
		delete(h.activity, ticketId)
	}
	act := h.activity[ticketId]
	h.mu.Unlock()
	h.BroadcastToTicket(ticketId, "typing", map[string]any{
		"ticket_id":     ticketId,
		"is_typing":     isTyping,
		"tool_activity": act,
	})
}

func (h *TicketHub) SetTicketActivity(ticketId int, activity string) {
	if ticketId <= 0 {
		return
	}
	h.mu.Lock()
	if h.typing == nil {
		h.typing = make(map[int]time.Time)
	}
	if h.activity == nil {
		h.activity = make(map[int]string)
	}
	h.typing[ticketId] = time.Now().Add(ticketTypingTTL)
	if activity == "" {
		delete(h.activity, ticketId)
	} else {
		h.activity[ticketId] = activity
	}
	h.mu.Unlock()
	h.BroadcastToTicket(ticketId, "typing", map[string]any{
		"ticket_id":     ticketId,
		"is_typing":     true,
		"tool_activity": activity,
	})
}

func (h *TicketHub) GetTicketActivity(ticketId int) string {
	if ticketId <= 0 {
		return ""
	}
	h.mu.RLock()
	until, ok := h.typing[ticketId]
	act := h.activity[ticketId]
	h.mu.RUnlock()
	if !ok || !time.Now().Before(until) {
		return ""
	}
	return act
}

func (h *TicketHub) IsTicketTyping(ticketId int) bool {
	if ticketId <= 0 {
		return false
	}
	h.mu.RLock()
	until, ok := h.typing[ticketId]
	h.mu.RUnlock()
	if !ok {
		return false
	}
	return time.Now().Before(until)
}

func (h *TicketHub) run() {
	for {
		select {
		case client := <-h.register:
			h.mu.Lock()
			h.clients[client] = true
			ticketID := client.TicketId
			h.mu.Unlock()
			h.BroadcastViewers(ticketID)
		case client := <-h.unregister:
			h.mu.Lock()
			_, existed := h.clients[client]
			if existed {
				delete(h.clients, client)
				close(client.Send)
			}
			ticketID := client.TicketId
			h.mu.Unlock()
			if existed {
				h.BroadcastViewers(ticketID)
			}
		}
	}
}

func (h *TicketHub) BroadcastToTicket(ticketId int, messageType string, data any) {
	payload := map[string]any{
		"type":      messageType,
		"ticket_id": ticketId,
		"data":      data,
		"timestamp": time.Now().Unix(),
	}

	bytes, err := common.Marshal(payload)
	if err != nil {
		common.SysError("failed to marshal ticket broadcast payload: " + err.Error())
		return
	}

	h.mu.RLock()
	defer h.mu.RUnlock()

	for client := range h.clients {
		// Send if client is listening to this ticket, or if client is an admin listening to all tickets
		if client.TicketId == ticketId || (client.Role >= common.RoleAdminUser && client.TicketId == 0) {
			select {
			case client.Send <- bytes:
			default:
				// Buffer full
			}
		}
	}
}

func (h *TicketHub) BroadcastToAdmins(messageType string, data any) {
	payload := map[string]any{
		"type":      messageType,
		"data":      data,
		"timestamp": time.Now().Unix(),
	}

	bytes, err := common.Marshal(payload)
	if err != nil {
		return
	}

	h.mu.RLock()
	defer h.mu.RUnlock()

	for client := range h.clients {
		if client.Role >= common.RoleAdminUser {
			select {
			case client.Send <- bytes:
			default:
			}
		}
	}
}

type TicketViewer struct {
	UserId   int    `json:"user_id"`
	Username string `json:"username"`
}

// BroadcastViewers tells everyone in a ticket which admins currently have it
// open. The UI uses this for the "currently viewing" box at the top.
func (h *TicketHub) BroadcastViewers(ticketId int) {
	if ticketId <= 0 {
		return
	}
	h.mu.RLock()
	seen := map[int]bool{}
	viewers := make([]TicketViewer, 0, 4)
	for client := range h.clients {
		if client.TicketId != ticketId || client.Role < common.RoleAdminUser || client.UserId <= 0 {
			continue
		}
		if seen[client.UserId] {
			continue
		}
		seen[client.UserId] = true
		viewers = append(viewers, TicketViewer{
			UserId:   client.UserId,
			Username: client.Username,
		})
	}
	h.mu.RUnlock()
	h.BroadcastToTicket(ticketId, "viewers", map[string]any{"viewers": viewers})
}

func (c *TicketClient) readPump() {
	defer func() {
		c.Hub.unregister <- c
		c.Conn.Close()
	}()

	c.Conn.SetReadLimit(65536)
	_ = c.Conn.SetReadDeadline(time.Now().Add(60 * time.Second))
	c.Conn.SetPongHandler(func(string) error {
		_ = c.Conn.SetReadDeadline(time.Now().Add(60 * time.Second))
		return nil
	})

	for {
		_, message, err := c.Conn.ReadMessage()
		if err != nil {
			break
		}

		var incoming map[string]any
		if err := common.Unmarshal(message, &incoming); err != nil {
			continue
		}

		msgType, _ := incoming["type"].(string)
		switch msgType {
		case "subscribe":
			if tid, ok := incoming["ticket_id"].(float64); ok && int(tid) > 0 {
				requestedId := int(tid)
				if c.Role >= common.RoleAdminUser {
					c.TicketId = requestedId
				} else if ticket, tErr := model.GetTicketById(requestedId); tErr == nil && ticket != nil && ticket.UserId == c.UserId && c.UserId > 0 {
					c.TicketId = requestedId
				}
				if c.TicketId == requestedId {
					c.Hub.BroadcastViewers(requestedId)
				}
			}
		case "ping":
			pongBytes, _ := common.Marshal(map[string]string{"type": "pong"})
			select {
			case c.Send <- pongBytes:
			default:
			}
		case "typing":
			ticketId := c.TicketId
			if tid, ok := incoming["ticket_id"].(float64); ok && int(tid) > 0 {
				ticketId = int(tid)
			}
			isTyping, _ := incoming["is_typing"].(bool)
			if ticketId > 0 && c.Role >= common.RoleAdminUser {
				c.Hub.SetTicketTyping(ticketId, isTyping)
			}
		case "presence":
			// A visitor reports their current page, widget state and live draft.
			ticketId := c.TicketId
			if tid, ok := incoming["ticket_id"].(float64); ok && int(tid) > 0 {
				ticketId = int(tid)
			}
			if ticketId <= 0 || c.Role >= common.RoleAdminUser || c.UserId <= 0 {
				continue
			}
			ticket, tErr := model.GetTicketById(ticketId)
			if tErr != nil || ticket == nil || ticket.UserId != c.UserId {
				continue
			}
			page, _ := incoming["page"].(string)
			widgetOpen, _ := incoming["widget_open"].(bool)
			draft, _ := incoming["draft"].(string)
			isTyping, _ := incoming["is_typing"].(bool)
			attachmentsCount := 0
			if rawCount, ok := incoming["attachments_count"].(float64); ok && rawCount > 0 {
				attachmentsCount = int(rawCount)
			}
			var attachments []TicketPresenceAttachment
			if rawAttachments, ok := incoming["attachments"]; ok && rawAttachments != nil {
				if encoded, mErr := common.Marshal(rawAttachments); mErr == nil {
					_ = common.Unmarshal(encoded, &attachments)
				}
			}
			c.Hub.SetUserPresence(ticketId, page, widgetOpen, draft, isTyping, attachments, attachmentsCount)
		case "send_message":
			// Live chat or ticket message sent over WebSocket
			content, _ := incoming["content"].(string)
			attachments, _ := incoming["attachments"].(string)
			ticketId := c.TicketId
			if tid, ok := incoming["ticket_id"].(float64); ok && int(tid) > 0 {
				ticketId = int(tid)
			}

			if ticketId > 0 && strings.TrimSpace(content) != "" {
				isAdmin := c.Role >= common.RoleAdminUser
				ticket, tErr := model.GetTicketById(ticketId)
				if tErr != nil || ticket == nil {
					continue
				}
				if !isAdmin && (c.UserId <= 0 || ticket.UserId != c.UserId) {
					continue
				}
				msg, err := model.AddTicketMessage(ticketId, c.UserId, isAdmin, content, attachments)
				if err == nil {
					c.Hub.BroadcastToTicket(ticketId, "new_message", msg)
					if isAdmin {
						NotifyUserTicketReplyEmail(ticket, content)
					} else {
						NotifyAdminNewTicketEmail(ticket, content)
					}
				}
			}
		}
	}
}

func (c *TicketClient) writePump() {
	ticker := time.NewTicker(30 * time.Second)
	defer func() {
		ticker.Stop()
		c.Conn.Close()
	}()

	for {
		select {
		case message, ok := <-c.Send:
			_ = c.Conn.SetWriteDeadline(time.Now().Add(10 * time.Second))
			if !ok {
				_ = c.Conn.WriteMessage(websocket.CloseMessage, []byte{})
				return
			}

			w, err := c.Conn.NextWriter(websocket.TextMessage)
			if err != nil {
				return
			}
			_, _ = w.Write(message)

			n := len(c.Send)
			for i := 0; i < n; i++ {
				_, _ = w.Write([]byte{'\n'})
				_, _ = w.Write(<-c.Send)
			}

			if err := w.Close(); err != nil {
				return
			}
		case <-ticker.C:
			_ = c.Conn.SetWriteDeadline(time.Now().Add(10 * time.Second))
			if err := c.Conn.WriteMessage(websocket.PingMessage, nil); err != nil {
				return
			}
		}
	}
}

func HandleTicketWebSocket(c *gin.Context, userId int, role int) {
	ticketIdStr := c.Query("ticket_id")
	ticketId := 0
	if ticketIdStr != "" {
		ticketId, _ = strconv.Atoi(ticketIdStr)
	}

	conn, err := upgrader.Upgrade(c.Writer, c.Request, nil)
	if err != nil {
		common.SysError("failed to upgrade ticket websocket: " + err.Error())
		return
	}

	username := ""
	if userId > 0 {
		if user, userErr := model.GetUserById(userId, false); userErr == nil && user != nil {
			username = user.Username
		}
	}
	client := &TicketClient{
		Hub:      GlobalTicketHub,
		Conn:     conn,
		UserId:   userId,
		Role:     role,
		Username: username,
		TicketId: ticketId,
		Send:     make(chan []byte, 256),
	}

	client.Hub.register <- client

	go client.writePump()
	go client.readPump()
}

func NotifyAdminNewTicketEmail(ticket *model.Ticket, initialMessage string) {
	setting := operation_setting.GetTicketSetting()
	if !setting.NotifyAdminOnNewTicket {
		return
	}

	go func() {
		defer func() {
			if r := recover(); r != nil {
				common.SysError(fmt.Sprintf("panic in NotifyAdminNewTicketEmail: %v", r))
			}
		}()

		rootUser := model.GetRootUser()
		if rootUser == nil || rootUser.Email == "" {
			return
		}

		subject, content := RenderEmail("ticket_created", "tr", map[string]string{
			"ticket_id":    strconv.Itoa(ticket.Id),
			"ticket_title": ticket.Title,
			"user_name":    ticket.UserName,
			"user_email":   ticket.UserEmail,
			"category":     ticket.Category,
			"priority":     ticket.Priority,
			"message":      initialMessage,
		})
		_ = common.SendEmailKind("ticket_created", "", rootUser.Id, subject, rootUser.Email, content)
	}()
}

func NotifyUserTicketReplyEmail(ticket *model.Ticket, replyMessage string) {
	setting := operation_setting.GetTicketSetting()
	if !setting.NotifyUserOnReply {
		return
	}

	go func() {
		defer func() {
			if r := recover(); r != nil {
				common.SysError(fmt.Sprintf("panic in NotifyUserTicketReplyEmail: %v", r))
			}
		}()

		if ticket.UserEmail == "" {
			user, err := model.GetUserById(ticket.UserId, false)
			if err != nil || user.Email == "" {
				return
			}
			ticket.UserEmail = user.Email
		}

		subject, content := RenderEmail("ticket_replied", "tr", map[string]string{
			"ticket_id":      strconv.Itoa(ticket.Id),
			"ticket_title":   ticket.Title,
			"reply_message":  replyMessage,
			"dashboard_link": PaymentReturnURL("/tickets"),
		})
		_ = common.SendEmailKind("ticket_replied", "", ticket.UserId, subject, ticket.UserEmail, content)
	}()
}
