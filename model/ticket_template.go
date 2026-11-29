package model

import (
	"errors"
	"strings"
	"time"
)

// TicketReplyTemplate stores an administrator's private reusable reply snippet.
// Templates are strictly isolated per AdminUserId so no admin can see or modify
// another admin's templates.
type TicketReplyTemplate struct {
	Id          int    `json:"id" gorm:"primaryKey"`
	AdminUserId int    `json:"admin_user_id" gorm:"index;not null"`
	Title       string `json:"title" gorm:"type:varchar(160);not null"`
	Content     string `json:"content" gorm:"type:text;not null"`
	CreatedAt   int64  `json:"created_at" gorm:"bigint"`
	UpdatedAt   int64  `json:"updated_at" gorm:"bigint"`
}

func ListTicketReplyTemplates(adminUserId int) ([]*TicketReplyTemplate, error) {
	if adminUserId <= 0 {
		return []*TicketReplyTemplate{}, nil
	}
	var items []*TicketReplyTemplate
	if err := DB.Where("admin_user_id = ?", adminUserId).
		Order("updated_at DESC, id DESC").
		Find(&items).Error; err != nil {
		return nil, err
	}
	return items, nil
}

func CreateTicketReplyTemplate(adminUserId int, title, content string) (*TicketReplyTemplate, error) {
	title = strings.TrimSpace(title)
	content = strings.TrimSpace(content)
	if adminUserId <= 0 {
		return nil, errors.New("invalid admin user")
	}
	if title == "" {
		return nil, errors.New("template title cannot be empty")
	}
	if content == "" {
		return nil, errors.New("template content cannot be empty")
	}
	now := time.Now().Unix()
	tpl := &TicketReplyTemplate{
		AdminUserId: adminUserId,
		Title:       title,
		Content:     content,
		CreatedAt:   now,
		UpdatedAt:   now,
	}
	if err := DB.Create(tpl).Error; err != nil {
		return nil, err
	}
	return tpl, nil
}

func UpdateTicketReplyTemplate(adminUserId, id int, title, content string) (*TicketReplyTemplate, error) {
	title = strings.TrimSpace(title)
	content = strings.TrimSpace(content)
	if title == "" {
		return nil, errors.New("template title cannot be empty")
	}
	if content == "" {
		return nil, errors.New("template content cannot be empty")
	}
	var tpl TicketReplyTemplate
	if err := DB.Where("id = ? AND admin_user_id = ?", id, adminUserId).First(&tpl).Error; err != nil {
		return nil, errors.New("template not found")
	}
	tpl.Title = title
	tpl.Content = content
	tpl.UpdatedAt = time.Now().Unix()
	if err := DB.Model(&tpl).Updates(map[string]any{
		"title":      tpl.Title,
		"content":    tpl.Content,
		"updated_at": tpl.UpdatedAt,
	}).Error; err != nil {
		return nil, err
	}
	return &tpl, nil
}

func DeleteTicketReplyTemplate(adminUserId, id int) error {
	res := DB.Where("id = ? AND admin_user_id = ?", id, adminUserId).Delete(&TicketReplyTemplate{})
	if res.Error != nil {
		return res.Error
	}
	if res.RowsAffected == 0 {
		return errors.New("template not found")
	}
	return nil
}
