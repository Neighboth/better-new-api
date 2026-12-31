package model

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"strings"
	"time"

	"gorm.io/gorm"
)

// PlaygroundChat stores an account-synced Playground conversation along with
// its multi-file Artifacts project, environment variables, and public share ID.
type PlaygroundChat struct {
	Id                int    `json:"id" gorm:"primaryKey;autoIncrement"`
	UserId            int    `json:"user_id" gorm:"index;not null"`
	ChatUUID          string `json:"chat_uuid" gorm:"type:varchar(64);uniqueIndex;not null"`
	Title             string `json:"title" gorm:"type:varchar(255)"`
	Model             string `json:"model" gorm:"type:varchar(128)"`
	MessagesJSON      string `json:"messages_json" gorm:"type:text"`
	ArtifactFilesJSON string `json:"artifact_files_json" gorm:"type:text"`
	ArtifactEnvJSON   string `json:"artifact_env_json" gorm:"type:text"`
	ShareId           string `json:"share_id" gorm:"type:varchar(64);index"`
	LastAccessedAt    int64  `json:"last_accessed_at" gorm:"index"`
	CreatedAt         int64  `json:"created_at"`
	UpdatedAt         int64  `json:"updated_at"`
}

func (PlaygroundChat) TableName() string {
	return "playground_chats"
}

// PlaygroundDownloadFile tracks downloadable files/ZIPs generated inside
// Playground sessions (under uploads/playground_downloads/<user_id>/) with
// global storage enforcement and automatic expiry cleanup.
type PlaygroundDownloadFile struct {
	Id          int    `json:"id" gorm:"primaryKey;autoIncrement"`
	UserId      int    `json:"user_id" gorm:"index;not null"`
	ChatUUID    string `json:"chat_uuid" gorm:"type:varchar(64);index"`
	FileUUID    string `json:"file_uuid" gorm:"type:varchar(64);uniqueIndex;not null"`
	Filename    string `json:"filename" gorm:"type:varchar(255);not null"`
	StoragePath string `json:"-" gorm:"type:varchar(512);not null"`
	SizeBytes   int64  `json:"size_bytes"`
	MimeType    string `json:"mime_type" gorm:"type:varchar(128)"`
	ExpiresAt   int64  `json:"expires_at" gorm:"index"`
	CreatedAt   int64  `json:"created_at"`
}

func (PlaygroundDownloadFile) TableName() string {
	return "playground_download_files"
}

func GenerateShortPlaygroundID(numBytes int) string {
	if numBytes <= 0 {
		numBytes = 12
	}
	buf := make([]byte, numBytes)
	_, _ = rand.Read(buf)
	return hex.EncodeToString(buf)
}

func ListPlaygroundChatsByUser(userId int, limit int) ([]PlaygroundChat, error) {
	if DB == nil {
		return nil, errors.New("database not initialized")
	}
	if limit <= 0 || limit > 200 {
		limit = 100
	}
	var chats []PlaygroundChat
	err := DB.Select("id", "user_id", "chat_uuid", "title", "model", "share_id", "last_accessed_at", "created_at", "updated_at").
		Where("user_id = ?", userId).
		Order("updated_at DESC").
		Limit(limit).
		Find(&chats).Error
	return chats, err
}

func GetPlaygroundChatByUUID(userId int, chatUUID string) (*PlaygroundChat, error) {
	if DB == nil {
		return nil, errors.New("database not initialized")
	}
	var chat PlaygroundChat
	err := DB.Where("user_id = ? AND chat_uuid = ?", userId, strings.TrimSpace(chatUUID)).First(&chat).Error
	if err != nil {
		return nil, err
	}
	return &chat, nil
}

func UpsertPlaygroundChat(chat *PlaygroundChat) error {
	if DB == nil {
		return errors.New("database not initialized")
	}
	now := time.Now().Unix()
	chat.ChatUUID = strings.TrimSpace(chat.ChatUUID)
	if chat.ChatUUID == "" {
		chat.ChatUUID = GenerateShortPlaygroundID(12)
	}
	if strings.TrimSpace(chat.ShareId) == "" {
		chat.ShareId = GenerateShortPlaygroundID(10)
	}
	chat.UpdatedAt = now
	chat.LastAccessedAt = now

	var existing PlaygroundChat
	err := DB.Where("user_id = ? AND chat_uuid = ?", chat.UserId, chat.ChatUUID).First(&existing).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		chat.CreatedAt = now
		return DB.Create(chat).Error
	}
	if err != nil {
		return err
	}

	if strings.TrimSpace(existing.ShareId) != "" {
		chat.ShareId = existing.ShareId
	}
	chat.Id = existing.Id
	chat.CreatedAt = existing.CreatedAt

	return DB.Model(&PlaygroundChat{}).
		Where("id = ? AND user_id = ?", existing.Id, chat.UserId).
		Updates(map[string]any{
			"title":               chat.Title,
			"model":               chat.Model,
			"messages_json":       chat.MessagesJSON,
			"artifact_files_json": chat.ArtifactFilesJSON,
			"artifact_env_json":   chat.ArtifactEnvJSON,
			"share_id":            chat.ShareId,
			"last_accessed_at":    now,
			"updated_at":          now,
		}).Error
}

// DeletePlaygroundChatPermanently removes a chat and its download metadata from DB,
// returning storage paths of any associated download files so the caller can remove them from disk.
func DeletePlaygroundChatPermanently(userId int, chatUUID string) ([]string, error) {
	if DB == nil {
		return nil, errors.New("database not initialized")
	}
	chatUUID = strings.TrimSpace(chatUUID)
	var files []PlaygroundDownloadFile
	_ = DB.Where("user_id = ? AND chat_uuid = ?", userId, chatUUID).Find(&files).Error
	paths := make([]string, 0, len(files))
	for _, f := range files {
		if f.StoragePath != "" {
			paths = append(paths, f.StoragePath)
		}
	}
	_ = DB.Where("user_id = ? AND chat_uuid = ?", userId, chatUUID).Delete(&PlaygroundDownloadFile{}).Error
	err := DB.Where("user_id = ? AND chat_uuid = ?", userId, chatUUID).Delete(&PlaygroundChat{}).Error
	return paths, err
}

func GetPlaygroundChatByShareId(shareId string) (*PlaygroundChat, error) {
	if DB == nil {
		return nil, errors.New("database not initialized")
	}
	var chat PlaygroundChat
	err := DB.Where("share_id = ?", strings.TrimSpace(shareId)).First(&chat).Error
	if err != nil {
		return nil, err
	}
	return &chat, nil
}

func TouchPlaygroundChatLastAccessed(chatId int) {
	if DB == nil || chatId <= 0 {
		return
	}
	_ = DB.Model(&PlaygroundChat{}).
		Where("id = ?", chatId).
		Update("last_accessed_at", time.Now().Unix()).Error
}

// TouchPlaygroundChatArtifact renews an artifact share only while the artifact
// payload is still present. The conditional update is the database half of the
// cleanup/access race: a cleanup that commits first makes the share unavailable,
// while an access that commits first prevents cleanup from clearing it.
func TouchPlaygroundChatArtifact(chatId int) (bool, error) {
	if DB == nil || chatId <= 0 {
		return false, errors.New("database not initialized")
	}
	result := DB.Model(&PlaygroundChat{}).
		Where("id = ? AND artifact_files_json <> '' AND artifact_files_json <> '{}' AND artifact_files_json <> '[]'", chatId).
		Update("last_accessed_at", time.Now().Unix())
	if result.Error != nil {
		return false, result.Error
	}
	return result.RowsAffected == 1, nil
}

// ClearStalePlaygroundArtifacts clears one chat only when its access time is
// still older than the cleanup cutoff and it still contains an artifact. The
// caller may remove the workspace only after this conditional claim succeeds.
func ClearStalePlaygroundArtifacts(chatId int, cutoff int64) (bool, error) {
	if DB == nil || chatId <= 0 {
		return false, errors.New("database not initialized")
	}
	result := DB.Model(&PlaygroundChat{}).
		Where("id = ? AND last_accessed_at > 0 AND last_accessed_at < ? AND artifact_files_json <> '' AND artifact_files_json <> '{}' AND artifact_files_json <> '[]'", chatId, cutoff).
		Updates(map[string]any{
			"artifact_files_json": "",
			"artifact_env_json":   "",
			"share_id":            "",
		})
	if result.Error != nil {
		return false, result.Error
	}
	return result.RowsAffected == 1, nil
}

// ListStaleArtifactChats returns chats whose artifacts/share links have not been
// accessed since idleCutoff and still have stored artifact content.
func ListStaleArtifactChats(idleCutoff int64) ([]PlaygroundChat, error) {
	if DB == nil {
		return nil, nil
	}
	var chats []PlaygroundChat
	err := DB.Where("last_accessed_at > 0 AND last_accessed_at < ? AND artifact_files_json <> '' AND artifact_files_json <> '{}' AND artifact_files_json <> '[]'", idleCutoff).
		Find(&chats).Error
	return chats, err
}

func ClearChatArtifactsByID(chatId int) error {
	if DB == nil {
		return nil
	}
	return DB.Model(&PlaygroundChat{}).Where("id = ?", chatId).Updates(map[string]any{
		"artifact_files_json": "",
		"artifact_env_json":   "",
		"share_id":            "",
	}).Error
}

func CreatePlaygroundDownloadFile(f *PlaygroundDownloadFile) error {
	if DB == nil {
		return errors.New("database not initialized")
	}
	if f.FileUUID == "" {
		f.FileUUID = GenerateShortPlaygroundID(12)
	}
	if f.CreatedAt == 0 {
		f.CreatedAt = time.Now().Unix()
	}
	return DB.Create(f).Error
}

func GetPlaygroundDownloadFileByUUID(fileUUID string) (*PlaygroundDownloadFile, error) {
	if DB == nil {
		return nil, errors.New("database not initialized")
	}
	var f PlaygroundDownloadFile
	err := DB.Where("file_uuid = ?", strings.TrimSpace(fileUUID)).First(&f).Error
	if err != nil {
		return nil, err
	}
	return &f, nil
}

func GetTotalPlaygroundDownloadBytes() (int64, error) {
	if DB == nil {
		return 0, nil
	}
	var total int64
	err := DB.Model(&PlaygroundDownloadFile{}).
		Select("COALESCE(SUM(size_bytes), 0)").
		Scan(&total).Error
	return total, err
}

func PopExpiredPlaygroundDownloads(now int64) ([]PlaygroundDownloadFile, error) {
	if DB == nil {
		return nil, nil
	}
	var expired []PlaygroundDownloadFile
	if err := DB.Where("expires_at > 0 AND expires_at <= ?", now).Find(&expired).Error; err != nil {
		return nil, err
	}
	if len(expired) > 0 {
		ids := make([]int, 0, len(expired))
		for _, f := range expired {
			ids = append(ids, f.Id)
		}
		_ = DB.Where("id IN ?", ids).Delete(&PlaygroundDownloadFile{}).Error
	}
	return expired, nil
}
