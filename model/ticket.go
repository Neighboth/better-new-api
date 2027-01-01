package model

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/QuantumNous/new-api/common"
	"gorm.io/gorm"
)

const (
	TicketStatusOpen     = "open"
	TicketStatusAnswered = "answered"
	TicketStatusClosed   = "closed"

	TicketPriorityLow    = "low"
	TicketPriorityNormal = "normal"
	TicketPriorityHigh   = "high"
	TicketPriorityUrgent = "urgent"

	TicketCategoryBilling        = "billing"
	TicketCategoryTechnical      = "technical"
	TicketCategoryAccount        = "account"
	TicketCategoryFeatureRequest = "feature_request"
	TicketCategoryOther          = "other"
)

type Ticket struct {
	Id              int    `json:"id" gorm:"primaryKey"`
	UserId          int    `json:"user_id" gorm:"index"`
	IsGuest         bool   `json:"is_guest" gorm:"default:false;index"`
	IsLiveSupport   bool   `json:"is_live_support" gorm:"default:false;index"`
	GuestContact    string `json:"guest_contact" gorm:"type:varchar(128);index"`              // email or phone
	GuestSessionKey string `json:"guest_session_key,omitempty" gorm:"type:varchar(64);index"` // secret token to retrieve guest ticket
	ClientIP        string `json:"client_ip" gorm:"type:varchar(64);index"`
	Title           string `json:"title" gorm:"type:varchar(255);not null"`
	Category        string `json:"category" gorm:"type:varchar(64);default:'technical'"`
	Priority        string `json:"priority" gorm:"type:varchar(32);default:'normal'"`
	Status          string `json:"status" gorm:"type:varchar(32);index;default:'open'"`
	LastReplyAt     int64  `json:"last_reply_at" gorm:"bigint;index"`
	IsClaimed       bool   `json:"is_claimed" gorm:"default:false;index"`
	AssignedAdminId int    `json:"assigned_admin_id" gorm:"default:0;index"`
	HumanConnected  bool   `json:"human_connected" gorm:"default:false;index"`
	Rating          int    `json:"rating" gorm:"default:0"`
	CreatedAt       int64  `json:"created_at" gorm:"bigint"`
	UpdatedAt       int64  `json:"updated_at" gorm:"bigint"`

	// Virtual fields for display
	UserName        string                `json:"user_name,omitempty" gorm:"-"`
	UserEmail       string                `json:"user_email,omitempty" gorm:"-"`
	UserRole        int                   `json:"user_role,omitempty" gorm:"-"`
	OAuthIdentities []TicketOAuthIdentity `json:"oauth_identities,omitempty" gorm:"-"`
}

// TicketOAuthIdentity is one external login identity bound to the account that
// opened the ticket. It lets staff recognise OAuth signups (for example a
// Discord ID and Discord username) without exposing the raw user record.
type TicketOAuthIdentity struct {
	Provider       string `json:"provider"`
	ProviderUserID string `json:"provider_user_id"`
	Username       string `json:"username,omitempty"`
}

type TicketMessage struct {
	Id                 int    `json:"id" gorm:"primaryKey"`
	TicketId           int    `json:"ticket_id" gorm:"index;not null"`
	UserId             int    `json:"user_id" gorm:"index;not null"`
	IsAdmin            bool   `json:"is_admin" gorm:"default:false"`
	IsSystem           bool   `json:"is_system" gorm:"default:false;index"`
	AIModel            string `json:"ai_model,omitempty" gorm:"type:varchar(255)"`
	AIModelDisplayName string `json:"ai_model_display_name,omitempty" gorm:"-"`
	Content            string `json:"content" gorm:"type:text;not null"`
	Attachments        string `json:"attachments" gorm:"type:text"`
	CreatedAt          int64  `json:"created_at" gorm:"bigint"`

	// Virtual fields for display
	UserName  string `json:"user_name,omitempty" gorm:"-"`
	UserEmail string `json:"user_email,omitempty" gorm:"-"`
	UserRole  int    `json:"user_role,omitempty" gorm:"-"`
}

func CreateTicket(ticket *Ticket, initialMessage string, attachments string) error {
	now := time.Now().Unix()
	ticket.CreatedAt = now
	ticket.UpdatedAt = now
	ticket.LastReplyAt = now
	if ticket.Status == "" {
		ticket.Status = TicketStatusOpen
	}
	if ticket.Priority == "" {
		ticket.Priority = TicketPriorityNormal
	}
	if ticket.Category == "" {
		ticket.Category = TicketCategoryTechnical
	}

	return DB.Transaction(func(tx *gorm.DB) error {
		if err := tx.Create(ticket).Error; err != nil {
			return err
		}

		if strings.TrimSpace(initialMessage) == "" && strings.TrimSpace(attachments) == "" {
			return nil
		}
		msg := &TicketMessage{
			TicketId:    ticket.Id,
			UserId:      ticket.UserId,
			IsAdmin:     false,
			Content:     initialMessage,
			Attachments: attachments,
			CreatedAt:   now,
		}
		return tx.Create(msg).Error
	})
}

func GetTicketById(id int) (*Ticket, error) {
	var ticket Ticket
	if err := DB.First(&ticket, "id = ?", id).Error; err != nil {
		return nil, err
	}
	if ticket.IsGuest {
		ticket.UserName = "Misafir (" + ticket.GuestContact + ")"
		ticket.UserEmail = ticket.GuestContact
		ticket.UserRole = 0
		return &ticket, nil
	}
	var user User
	if err := DB.Select("id, username, email, role, github_id, discord_id, discord_username, oidc_id, wechat_id, telegram_id, linux_do_id").First(&user, "id = ?", ticket.UserId).Error; err == nil {
		ticket.UserName = user.Username
		ticket.UserEmail = user.Email
		ticket.UserRole = user.Role
		attachTicketOAuthIdentities([]*Ticket{&ticket}, map[int]*User{user.Id: &user})
	}
	return &ticket, nil
}

func builtinTicketOAuthIdentities(user *User) []TicketOAuthIdentity {
	identities := make([]TicketOAuthIdentity, 0, 6)
	if user.GitHubId != "" {
		identities = append(identities, TicketOAuthIdentity{Provider: "GitHub", ProviderUserID: user.GitHubId})
	}
	if user.DiscordId != "" {
		identities = append(identities, TicketOAuthIdentity{Provider: "Discord", ProviderUserID: user.DiscordId, Username: user.DiscordUsername})
	}
	if user.OidcId != "" {
		identities = append(identities, TicketOAuthIdentity{Provider: "OIDC", ProviderUserID: user.OidcId})
	}
	if user.WeChatId != "" {
		identities = append(identities, TicketOAuthIdentity{Provider: "WeChat", ProviderUserID: user.WeChatId})
	}
	if user.TelegramId != "" {
		identities = append(identities, TicketOAuthIdentity{Provider: "Telegram", ProviderUserID: user.TelegramId})
	}
	if user.LinuxDOId != "" {
		identities = append(identities, TicketOAuthIdentity{Provider: "LinuxDO", ProviderUserID: user.LinuxDOId})
	}
	return identities
}

// attachTicketOAuthIdentities enriches tickets with their creator's built-in and
// custom OAuth identities in one batch, so list responses stay free of N+1
// queries even when several tickets share the same user.
func attachTicketOAuthIdentities(tickets []*Ticket, users map[int]*User) {
	userIDs := make([]int, 0, len(users))
	for id := range users {
		if id > 0 {
			userIDs = append(userIDs, id)
		}
	}
	bindingsByUser := map[int][]*UserOAuthBinding{}
	providerNames := map[int]string{}
	if len(userIDs) > 0 {
		var bindings []*UserOAuthBinding
		if err := DB.Where("user_id IN ?", userIDs).Find(&bindings).Error; err == nil {
			providerIDs := make([]int, 0, len(bindings))
			for _, binding := range bindings {
				bindingsByUser[binding.UserId] = append(bindingsByUser[binding.UserId], binding)
				providerIDs = append(providerIDs, binding.ProviderId)
			}
			if len(providerIDs) > 0 {
				var providers []CustomOAuthProvider
				if err := DB.Select("id, name").Where("id IN ?", providerIDs).Find(&providers).Error; err == nil {
					for _, provider := range providers {
						providerNames[provider.Id] = provider.Name
					}
				}
			}
		}
	}

	for _, ticket := range tickets {
		user := users[ticket.UserId]
		if user == nil {
			continue
		}
		identities := builtinTicketOAuthIdentities(user)
		for _, binding := range bindingsByUser[ticket.UserId] {
			name := providerNames[binding.ProviderId]
			if name == "" {
				name = fmt.Sprintf("OAuth #%d", binding.ProviderId)
			}
			identities = append(identities, TicketOAuthIdentity{
				Provider:       name,
				ProviderUserID: binding.ProviderUserId,
			})
		}
		ticket.OAuthIdentities = identities
	}
}

func GetTicketBySessionKey(sessionKey string) (*Ticket, error) {
	if strings.TrimSpace(sessionKey) == "" {
		return nil, errors.New("empty session key")
	}
	var ticket Ticket
	if err := DB.First(&ticket, "guest_session_key = ?", sessionKey).Error; err != nil {
		return nil, err
	}
	ticket.UserName = "Misafir (" + ticket.GuestContact + ")"
	ticket.UserEmail = ticket.GuestContact
	return &ticket, nil
}

func GetTicketMessages(ticketId int) ([]*TicketMessage, error) {
	var messages []*TicketMessage
	if err := DB.Where("ticket_id = ?", ticketId).Order("created_at ASC").Find(&messages).Error; err != nil {
		return nil, err
	}

	userIds := make([]int, 0, len(messages))
	userMap := make(map[int]*User)
	for _, msg := range messages {
		if msg.UserId > 0 {
			if _, exists := userMap[msg.UserId]; !exists {
				userIds = append(userIds, msg.UserId)
				userMap[msg.UserId] = nil
			}
		}
	}

	if len(userIds) > 0 {
		var users []*User
		if err := DB.Select("id, username, email, role").Where("id IN ?", userIds).Find(&users).Error; err == nil {
			for _, u := range users {
				userMap[u.Id] = u
			}
		}
	}

	for _, msg := range messages {
		if msg.AIModel != "" {
			msg.AIModelDisplayName = GetModelDisplayName(msg.AIModel)
		}
		if msg.UserId == 0 {
			if msg.IsSystem {
				msg.UserName = "System"
			} else if msg.IsAdmin {
				msg.UserName = "Destek Yetkilisi"
			} else {
				msg.UserName = "Misafir"
			}
		} else if u := userMap[msg.UserId]; u != nil {
			msg.UserName = u.Username
			msg.UserEmail = u.Email
			msg.UserRole = u.Role
		}
	}

	return messages, nil
}

func GetUserTickets(userId int, page, pageSize int, status, search string, liveSupportOnly ...bool) ([]*Ticket, int64, error) {
	if page < 1 {
		page = 1
	}
	if pageSize < 1 || pageSize > 100 {
		pageSize = 20
	}

	var tickets []*Ticket
	var total int64

	query := DB.Model(&Ticket{}).Where("user_id = ?", userId)
	if len(liveSupportOnly) > 0 && liveSupportOnly[0] {
		query = query.Where("is_live_support = 1")
	} else {
		query = query.Where("is_live_support = 0 OR is_live_support IS NULL")
	}
	if status != "" && status != "all" {
		query = query.Where("status = ?", status)
	}
	if search != "" {
		query = query.Where("title LIKE ?", "%"+strings.TrimSpace(search)+"%")
	}

	if err := query.Count(&total).Error; err != nil {
		return nil, 0, err
	}

	offset := (page - 1) * pageSize
	if err := query.Order("last_reply_at DESC").Offset(offset).Limit(pageSize).Find(&tickets).Error; err != nil {
		return nil, 0, err
	}

	return tickets, total, nil
}

func GetExpiredLiveSupportTickets(cutoff int64, limit int) ([]*Ticket, error) {
	if limit <= 0 || limit > 1000 {
		limit = 100
	}
	var tickets []*Ticket
	err := DB.Where("is_live_support = ? AND last_reply_at <= ?", true, cutoff).
		Order("last_reply_at ASC").Limit(limit).Find(&tickets).Error
	return tickets, err
}

func GetAllTickets(page, pageSize int, status, category, priority, search string) ([]*Ticket, int64, error) {
	if page < 1 {
		page = 1
	}
	if pageSize < 1 || pageSize > 100 {
		pageSize = 20
	}

	var tickets []*Ticket
	var total int64

	query := DB.Model(&Ticket{})
	if status != "" && status != "all" {
		query = query.Where("status = ?", status)
	}
	if category != "" && category != "all" {
		query = query.Where("category = ?", category)
	}
	if priority != "" && priority != "all" {
		query = query.Where("priority = ?", priority)
	}
	if search != "" {
		search = strings.TrimSpace(search)
		like := "%" + search + "%"
		query = query.Where(
			"title LIKE ? OR client_ip LIKE ? OR guest_contact LIKE ? OR user_id IN (SELECT id FROM users WHERE username LIKE ? OR email LIKE ?)",
			like, like, like, like, like,
		)
	}

	if err := query.Count(&total).Error; err != nil {
		return nil, 0, err
	}

	offset := (page - 1) * pageSize
	if err := query.Order("CASE WHEN is_live_support = 1 AND status != 'closed' THEN 0 ELSE 1 END").
		Order("last_reply_at DESC").Offset(offset).Limit(pageSize).Find(&tickets).Error; err != nil {
		return nil, 0, err
	}

	userIds := make([]int, 0, len(tickets))
	userMap := make(map[int]*User)
	for _, t := range tickets {
		if _, exists := userMap[t.UserId]; !exists {
			userIds = append(userIds, t.UserId)
			userMap[t.UserId] = nil
		}
	}

	if len(userIds) > 0 {
		var users []*User
		if err := DB.Select("id, username, email, role, github_id, discord_id, discord_username, oidc_id, wechat_id, telegram_id, linux_do_id").Where("id IN ?", userIds).Find(&users).Error; err == nil {
			for _, u := range users {
				userMap[u.Id] = u
			}
		}
	}

	for _, t := range tickets {
		if t.IsGuest {
			t.UserName = "Misafir (" + t.GuestContact + ")"
			t.UserEmail = t.GuestContact
		} else if u := userMap[t.UserId]; u != nil {
			t.UserName = u.Username
			t.UserEmail = u.Email
			t.UserRole = u.Role
		}
	}
	attachTicketOAuthIdentities(tickets, userMap)

	return tickets, total, nil
}

func CreateGuestTicket(contact string, initialMessage string, clientIP ...string) (*Ticket, error) {
	now := time.Now().Unix()
	ip := ""
	if len(clientIP) > 0 {
		ip = strings.TrimSpace(clientIP[0])
	}
	ticket := &Ticket{
		Title:           "Canlı Destek (" + contact + ")",
		Category:        TicketCategoryTechnical,
		Priority:        TicketPriorityNormal,
		Status:          TicketStatusOpen,
		UserId:          0,
		IsGuest:         true,
		IsLiveSupport:   true,
		GuestContact:    contact,
		GuestSessionKey: common.GetUUID(),
		ClientIP:        ip,
		CreatedAt:       now,
		UpdatedAt:       now,
		LastReplyAt:     now,
	}

	err := DB.Transaction(func(tx *gorm.DB) error {
		if err := tx.Create(ticket).Error; err != nil {
			return err
		}

		msg := &TicketMessage{
			TicketId:  ticket.Id,
			UserId:    0,
			IsAdmin:   false,
			Content:   initialMessage,
			CreatedAt: now,
		}
		return tx.Create(msg).Error
	})
	if err != nil {
		return nil, err
	}
	return ticket, nil
}

func AddGuestTicketMessage(sessionKey string, content string, attachments string) (*TicketMessage, error) {
	ticket, err := GetTicketBySessionKey(sessionKey)
	if err != nil {
		return nil, err
	}
	if ticket.Status == TicketStatusClosed {
		return nil, errors.New("cannot reply to a closed ticket")
	}

	now := time.Now().Unix()
	msg := &TicketMessage{
		TicketId:    ticket.Id,
		UserId:      0,
		IsAdmin:     false,
		Content:     content,
		Attachments: attachments,
		CreatedAt:   now,
	}

	err = DB.Transaction(func(tx *gorm.DB) error {
		if err := tx.Create(msg).Error; err != nil {
			return err
		}

		return tx.Model(&Ticket{}).Where("id = ?", ticket.Id).Updates(map[string]interface{}{
			"last_reply_at": now,
			"updated_at":    now,
			"status":        TicketStatusOpen,
		}).Error
	})
	if err != nil {
		return nil, err
	}
	msg.UserName = "Misafir"
	msg.UserEmail = ticket.GuestContact
	return msg, nil
}

func AddTicketMessage(ticketId int, userId int, isAdmin bool, content string, attachments string) (*TicketMessage, error) {
	return addTicketMessage(ticketId, userId, isAdmin, content, attachments, "")
}

// AddAITicketMessage stores the model used for an assistant reply with the message.
func AddAITicketMessage(ticketId int, modelID string, content string) (*TicketMessage, error) {
	return addTicketMessage(ticketId, 0, true, content, "", strings.TrimSpace(modelID))
}

func addTicketMessage(ticketId int, userId int, isAdmin bool, content string, attachments string, aiModel string) (*TicketMessage, error) {
	if strings.TrimSpace(content) == "" && strings.TrimSpace(attachments) == "" {
		return nil, errors.New("content cannot be empty")
	}

	now := time.Now().Unix()
	msg := &TicketMessage{
		TicketId:    ticketId,
		UserId:      userId,
		IsAdmin:     isAdmin,
		AIModel:     aiModel,
		Content:     content,
		Attachments: attachments,
		CreatedAt:   now,
	}

	err := DB.Transaction(func(tx *gorm.DB) error {
		if err := tx.Create(msg).Error; err != nil {
			return err
		}

		updates := map[string]interface{}{
			"last_reply_at": now,
			"updated_at":    now,
		}
		if isAdmin {
			updates["status"] = TicketStatusAnswered
		} else {
			updates["status"] = TicketStatusOpen
		}

		return tx.Model(&Ticket{}).Where("id = ?", ticketId).Updates(updates).Error
	})
	if err != nil {
		return nil, err
	}

	if userId == 0 {
		if isAdmin {
			msg.UserName = "Support Agent"
		} else {
			msg.UserName = "Guest"
		}
	} else {
		var user User
		if err := DB.Select("username, email, role").First(&user, "id = ?", userId).Error; err == nil {
			msg.UserName = user.Username
			msg.UserEmail = user.Email
			msg.UserRole = user.Role
		}
	}

	if msg.AIModel != "" {
		msg.AIModelDisplayName = GetModelDisplayName(msg.AIModel)
	}
	return msg, nil
}

// AddSystemTicketMessage records a centered system notice (for example the
// human-support hand-off). It is idempotent for identical content so a double
// click or a retried request cannot create two "representative joined" lines.
func AddSystemTicketMessage(ticketId int, content string) (*TicketMessage, error) {
	content = strings.TrimSpace(content)
	if ticketId <= 0 || content == "" {
		return nil, errors.New("invalid system message")
	}
	var existing TicketMessage
	if err := DB.Where("ticket_id = ? AND is_system = ? AND content = ?", ticketId, true, content).
		Order("id DESC").First(&existing).Error; err == nil {
		return &existing, nil
	}
	now := time.Now().Unix()
	msg := &TicketMessage{
		TicketId:  ticketId,
		UserId:    0,
		IsAdmin:   false,
		IsSystem:  true,
		Content:   content,
		CreatedAt: now,
	}
	if err := DB.Create(msg).Error; err != nil {
		return nil, err
	}
	_ = DB.Model(&Ticket{}).Where("id = ?", ticketId).Updates(map[string]interface{}{
		"last_reply_at": now,
		"updated_at":    now,
	}).Error
	return msg, nil
}

func UpdateTicketStatus(ticketId int, status string) error {
	now := time.Now().Unix()
	if status == "waiting_user" {
		status = TicketStatusAnswered
	}
	return DB.Model(&Ticket{}).Where("id = ?", ticketId).Updates(map[string]interface{}{
		"status":     status,
		"updated_at": now,
	}).Error
}

func UpdateTicketPriority(ticketId int, priority string) error {
	now := time.Now().Unix()
	return DB.Model(&Ticket{}).Where("id = ?", ticketId).Updates(map[string]interface{}{
		"priority":   priority,
		"updated_at": now,
	}).Error
}

func removeTicketMediaDir(ticketId int) {
	if ticketId <= 0 {
		return
	}
	_ = os.RemoveAll(filepath.Join("uploads", "ticket_medias", strconv.Itoa(ticketId)))
}

func DeleteTicket(ticketId int) error {
	err := DB.Transaction(func(tx *gorm.DB) error {
		if err := tx.Where("ticket_id = ?", ticketId).Delete(&TicketMessage{}).Error; err != nil {
			return err
		}
		return tx.Where("id = ?", ticketId).Delete(&Ticket{}).Error
	})
	if err == nil {
		removeTicketMediaDir(ticketId)
	}
	return err
}

func DeleteTicketPermanently(ticketId int) error {
	return DeleteTicket(ticketId)
}

func DeleteLiveSupportTicketIfInactive(ticketId int, cutoff int64) (bool, error) {
	deleted := false
	err := DB.Transaction(func(tx *gorm.DB) error {
		result := tx.Where("id = ? AND is_live_support = ? AND last_reply_at <= ?", ticketId, true, cutoff).Delete(&Ticket{})
		if result.Error != nil {
			return result.Error
		}
		if result.RowsAffected == 0 {
			return nil
		}
		if err := tx.Where("ticket_id = ?", ticketId).Delete(&TicketMessage{}).Error; err != nil {
			return err
		}
		deleted = true
		return nil
	})
	if err == nil && deleted {
		removeTicketMediaDir(ticketId)
	}
	return deleted, err
}

func GenerateTicketTranscript(ticket *Ticket, messages []*TicketMessage) string {
	var sb strings.Builder
	sb.WriteString("# Destek Talebi Görüşme Geçmişi (Transcript)\n\n")
	sb.WriteString(fmt.Sprintf("- **Talep No:** #%d\n", ticket.Id))
	sb.WriteString(fmt.Sprintf("- **Başlık:** %s\n", ticket.Title))
	sb.WriteString(fmt.Sprintf("- **Kategori:** %s\n", ticket.Category))
	sb.WriteString(fmt.Sprintf("- **Öncelik:** %s\n", ticket.Priority))
	sb.WriteString(fmt.Sprintf("- **Durum:** %s\n", ticket.Status))
	if ticket.IsGuest {
		sb.WriteString(fmt.Sprintf("- **Kullanıcı:** Misafir (%s)\n", ticket.GuestContact))
	} else {
		sb.WriteString(fmt.Sprintf("- **Kullanıcı:** %s (%s)\n", ticket.UserName, ticket.UserEmail))
	}
	sb.WriteString(fmt.Sprintf("- **Oluşturulma Tarihi:** %s\n\n", time.Unix(ticket.CreatedAt, 0).Format("2006-01-02 15:04:05")))
	sb.WriteString("---\n\n## Mesajlar\n\n")

	for _, msg := range messages {
		sender := msg.UserName
		if sender == "" {
			if msg.IsAdmin {
				sender = "Destek Yetkilisi"
			} else {
				sender = "Kullanıcı"
			}
		}
		roleLabel := "Kullanıcı"
		if msg.IsAdmin {
			roleLabel = "Destek Ekibi"
		}
		tStr := time.Unix(msg.CreatedAt, 0).Format("2006-01-02 15:04:05")
		sb.WriteString(fmt.Sprintf("### [%s] %s (%s)\n\n", tStr, sender, roleLabel))
		sb.WriteString(msg.Content + "\n\n")
		if msg.Attachments != "" {
			sb.WriteString(fmt.Sprintf("*Ekler:* %s\n\n", msg.Attachments))
		}
	}
	return sb.String()
}

func CountGuestTicketsCreatedSinceByIP(clientIP string, sinceUnix int64) (int64, error) {
	ip := NormalizeBannedIP(clientIP)
	if ip == "" {
		return 0, nil
	}
	var count int64
	err := DB.Model(&Ticket{}).
		Where("is_guest = ? AND client_ip = ? AND created_at >= ?", true, ip, sinceUnix).
		Count(&count).Error
	return count, err
}

func CountUserTicketsCreatedSince(userId int, sinceUnix int64) (int64, error) {
	var count int64
	err := DB.Model(&Ticket{}).
		Where("is_guest = ? AND user_id = ? AND created_at >= ?", false, userId, sinceUnix).
		Count(&count).Error
	return count, err
}

func GetLastTicketCreatedAtByIP(clientIP string) (int64, error) {
	ip := NormalizeBannedIP(clientIP)
	if ip == "" {
		return 0, nil
	}
	var lastCreatedAt int64
	err := DB.Model(&Ticket{}).
		Select("created_at").
		Where("client_ip = ?", ip).
		Order("created_at DESC").
		Limit(1).
		Scan(&lastCreatedAt).Error
	return lastCreatedAt, err
}

func UpdateTicketRating(ticketId int, rating int) error {
	if rating < 1 || rating > 5 {
		return errors.New("rating must be between 1 and 5")
	}
	return DB.Model(&Ticket{}).Where("id = ?", ticketId).Updates(map[string]any{
		"rating":     rating,
		"updated_at": time.Now().Unix(),
	}).Error
}

func MigrateLegacyTicketStatus() {
	if DB != nil && DB.Migrator().HasTable("tickets") {
		_ = DB.Model(&Ticket{}).Where("status = ?", "waiting_user").Update("status", TicketStatusAnswered).Error
	}
}
