package model

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"time"

	"github.com/QuantumNous/new-api/common"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

const DiscordAnonymousRetention = 72 * time.Hour
const DiscordMediaRelayHeader = "X-Discord-Media-Claim"

var ErrDiscordMediaUnavailable = errors.New("Discord media unavailable")
var ErrDiscordMediaReferenced = errors.New("Discord media file still referenced")

// DiscordMedia is server-owned provenance, independent of the relay's billing
// account and of browser-writable Studio payloads. Keep tombstones so a delayed
// worker or interaction cannot resurrect an expired result.
type DiscordMedia struct {
	ID              string `gorm:"primaryKey;size:48" json:"-"`
	TaskID          string `gorm:"size:64;index" json:"-"`
	Kind            string `gorm:"size:8;not null" json:"-"`
	DiscordUserID   string `gorm:"size:32;not null;index" json:"-"`
	DiscordUsername string `gorm:"size:128;not null" json:"-"`
	SiteUserID      int    `gorm:"not null;index" json:"-"`
	BillingUserID   int    `gorm:"not null;index" json:"-"`
	TokenID         int    `gorm:"not null" json:"-"`
	GuildID         string `gorm:"size:32" json:"-"`
	ChannelID       string `gorm:"size:32;not null" json:"-"`
	MessageID       string `gorm:"size:32" json:"-"`
	FileMessageID   string `gorm:"size:32" json:"-"`
	Prompt          string `gorm:"type:text" json:"-"`
	Model           string `gorm:"size:191" json:"-"`
	ClaimHash       string `gorm:"size:64;uniqueIndex" json:"-"`
	ClaimedAt       int64  `json:"-"`
	CreatedAt       int64  `gorm:"not null" json:"-"`
	ExpiresAt       int64  `gorm:"not null;index" json:"-"`
	ActiveUntil     int64  `gorm:"not null" json:"-"`
	DeletedAt       int64  `gorm:"not null;index" json:"-"`
	CleanedAt       int64  `gorm:"not null" json:"-"`
	Version         int64  `gorm:"not null" json:"-"`
}

// Paths are journaled before opening a file, including partials and old
// watermark-config cache variants. Never derive deletion paths from a URL.
type DiscordMediaFile struct {
	ID      int64  `gorm:"primaryKey;autoIncrement"`
	MediaID string `gorm:"size:48;not null;index;uniqueIndex:uk_discord_media_file"`
	Path    string `gorm:"size:512;not null;uniqueIndex:uk_discord_media_file"`
}

func CreateDiscordMedia(media *DiscordMedia) (string, error) {
	if DB == nil || media == nil || media.DiscordUserID == "" || media.ChannelID == "" || media.BillingUserID <= 0 || media.TokenID <= 0 || (media.Kind != "image" && media.Kind != "video") {
		return "", ErrDiscordMediaUnavailable
	}
	id, err := common.GenerateRandomCharsKey(32)
	if err != nil {
		return "", err
	}
	claim, err := common.GenerateRandomCharsKey(48)
	if err != nil {
		return "", err
	}
	media.ID = "dm_" + id
	if media.Kind == "video" {
		media.TaskID = GenerateTaskID()
	}
	media.CreatedAt = time.Now().Unix()
	media.ActiveUntil = media.CreatedAt + int64((15*time.Minute)/time.Second)
	if media.SiteUserID == 0 {
		media.ExpiresAt = media.CreatedAt + int64(DiscordAnonymousRetention/time.Second)
	}
	hash := sha256.Sum256([]byte(claim))
	media.ClaimHash = hex.EncodeToString(hash[:])
	return claim, DB.Create(media).Error
}

// ClaimDiscordMedia runs only after normal token authentication. A copied
// header cannot change the owner, token, kind, public task ID or retention.
func ClaimDiscordMedia(claim string, tokenID, userID int, kind string) (*DiscordMedia, error) {
	if DB == nil || len(claim) != 48 || tokenID <= 0 || userID <= 0 {
		return nil, ErrDiscordMediaUnavailable
	}
	hash := sha256.Sum256([]byte(claim))
	var media DiscordMedia
	err := DB.Transaction(func(tx *gorm.DB) error {
		if err := lockForUpdate(tx).Where("claim_hash = ? AND token_id = ? AND billing_user_id = ? AND kind = ? AND claimed_at = 0 AND deleted_at = 0 AND active_until > ?", hex.EncodeToString(hash[:]), tokenID, userID, kind, time.Now().Unix()).First(&media).Error; err != nil {
			return ErrDiscordMediaUnavailable
		}
		result := tx.Model(&DiscordMedia{}).Where("id = ? AND claimed_at = 0 AND deleted_at = 0", media.ID).Update("claimed_at", time.Now().Unix())
		if result.Error != nil {
			return result.Error
		}
		if result.RowsAffected != 1 {
			return ErrDiscordMediaUnavailable
		}
		return nil
	})
	return &media, err
}

func DiscordMediaUsernamesByTaskIDs(taskIDs []string) (map[string]string, error) {
	names := make(map[string]string)
	if DB == nil || len(taskIDs) == 0 {
		return names, nil
	}
	var rows []DiscordMedia
	err := DB.Select("task_id", "discord_username").
		Where("site_user_id = 0 AND task_id IN ?", taskIDs).
		Find(&rows).Error
	if err != nil {
		return nil, err
	}
	for _, row := range rows {
		if row.TaskID != "" && row.DiscordUsername != "" {
			names[row.TaskID] = row.DiscordUsername
		}
	}
	return names, nil
}

func DiscordMediaStorageActive(id string) (bool, error) {
	if id == "" || DB == nil {
		return true, nil
	}
	var media DiscordMedia
	if err := DB.Select("deleted_at", "expires_at").First(&media, "id = ?", id).Error; err != nil {
		return false, err
	}
	now := time.Now().Unix()
	return media.DeletedAt == 0 && (media.ExpiresAt == 0 || media.ExpiresAt > now), nil
}

func GetDiscordMediaComponent(id, userID, guildID, channelID, messageID string) (*DiscordMedia, error) {
	if DB == nil || id == "" || userID == "" || channelID == "" || messageID == "" {
		return nil, ErrDiscordMediaUnavailable
	}
	var media DiscordMedia
	err := DB.Where("id = ? AND discord_user_id = ? AND guild_id = ? AND channel_id = ? AND message_id = ? AND deleted_at = 0", id, userID, guildID, channelID, messageID).
		Where("expires_at = 0 OR expires_at > ?", time.Now().Unix()).First(&media).Error
	return &media, err
}

func BindDiscordMediaMessages(id, channelID, messageID, fileMessageID string) error {
	if DB == nil || messageID == "" {
		return ErrDiscordMediaUnavailable
	}
	result := DB.Model(&DiscordMedia{}).Where("id = ? AND channel_id = ? AND deleted_at = 0", id, channelID).
		Updates(map[string]any{"message_id": messageID, "file_message_id": fileMessageID})
	if result.Error == nil && result.RowsAffected != 1 {
		return ErrDiscordMediaUnavailable
	}
	return result.Error
}

// DiscordMediaFilePath accepts only backend-owned, relative upload locations.
// The caller still checks live references before removing any journaled file.
func DiscordMediaFilePath(media *DiscordMedia, path string) bool {
	path = filepath.FromSlash(path)
	if media == nil || !filepath.IsLocal(path) || strings.Contains(path, ":") || filepath.Clean(path) != path {
		return false
	}
	p := filepath.ToSlash(path)
	if media.Kind == "image" {
		name := strings.TrimPrefix(p, "uploads/discord/"+media.ID+"/")
		return strings.HasPrefix(p, "uploads/discord/"+media.ID+"/") && name != "" && !strings.Contains(name, "/")
	}
	videoPrefix := fmt.Sprintf("uploads/videos/%d/", media.BillingUserID)
	if strings.HasPrefix(p, videoPrefix) {
		name := strings.TrimPrefix(p, videoPrefix)
		return name != "" && !strings.Contains(name, "/")
	}
	cacheName := strings.TrimPrefix(p, "uploads/media_cache/")
	if !strings.HasPrefix(p, "uploads/media_cache/") || cacheName == "" || strings.Contains(cacheName, "/") {
		return false
	}
	if strings.HasPrefix(cacheName, media.ID+"_") {
		return true
	}
	// Watermarked proxy caches are named from a hash of task ID and config.
	// The journal row is still task/media specific; this only validates shape.
	return strings.HasPrefix(cacheName, "wm_") &&
		(strings.HasSuffix(cacheName, ".mp4") || strings.HasSuffix(cacheName, ".mp4.tmp") || strings.HasSuffix(cacheName, ".mp4.tmp.wm.mp4"))
}

func fenceDiscordMedia(tx *gorm.DB, id string) error {
	now := time.Now().Unix()
	result := tx.Model(&DiscordMedia{}).Where("id = ? AND deleted_at = 0", id).
		Where("expires_at = 0 OR expires_at > ?", now).UpdateColumn("version", gorm.Expr("version + 1"))
	if result.Error != nil {
		return result.Error
	}
	if result.RowsAffected != 1 {
		return ErrDiscordMediaUnavailable
	}
	return nil
}

// JournalDiscordMediaFiles commits expected paths before the first file is
// created. Long downloads happen outside a database transaction; the final
// local rename still takes the row fence through FenceDiscordMediaFileWrite.
func JournalDiscordMediaFiles(id string, paths []string) error {
	if id == "" {
		return nil
	}
	if DB == nil || len(paths) == 0 {
		return ErrDiscordMediaUnavailable
	}
	return DB.Transaction(func(tx *gorm.DB) error {
		if err := fenceDiscordMedia(tx, id); err != nil {
			return err
		}
		var media DiscordMedia
		if err := tx.First(&media, "id = ?", id).Error; err != nil {
			return err
		}
		for _, path := range paths {
			if !DiscordMediaFilePath(&media, path) {
				return ErrDiscordMediaUnavailable
			}
			if err := tx.Clauses(clause.OnConflict{DoNothing: true}).Create(&DiscordMediaFile{MediaID: id, Path: filepath.ToSlash(path)}).Error; err != nil {
				return err
			}
		}
		return nil
	})
}

// FenceDiscordMediaFileWrite serializes a short local filesystem commit with
// cleanup. write must not perform network or database operations.
func FenceDiscordMediaFileWrite(id string, write func() error) error {
	if id == "" {
		return write()
	}
	return DB.Transaction(func(tx *gorm.DB) error {
		if err := fenceDiscordMedia(tx, id); err != nil {
			return err
		}
		return write()
	})
}

// WithDiscordMediaFiles first commits the journal, then holds a DB write fence
// for filesystem work. A crash cannot lose the paths and a delayed writer cannot
// recreate files after cleanup. write must not make database calls.
func WithDiscordMediaFiles(id string, paths []string, write func() error) error {
	if err := JournalDiscordMediaFiles(id, paths); err != nil {
		return err
	}
	return FenceDiscordMediaFileWrite(id, write)
}

func FinishDiscordMedia(id string) error {
	return DB.Model(&DiscordMedia{}).Where("id = ?", id).Update("active_until", 0).Error
}

// ExpiredDiscordMedia is keyset paginated so a protected or failing file does
// not starve later owners. Tombstones are retained and retried after a restart.
func ExpiredDiscordMedia(now int64, after string) ([]DiscordMedia, error) {
	var rows []DiscordMedia
	err := DB.Where("site_user_id = 0 AND expires_at > 0 AND expires_at <= ? AND active_until <= ? AND cleaned_at = 0 AND id > ?", now, now, after).
		Order("id").Limit(100).Find(&rows).Error
	return rows, err
}

// CleanupDiscordMedia commits the tombstone before touching disk. Writers and
// deleters take the same row's write lock, including on SQLite. The callback
// performs only a confined file removal; it must not call the database.
func CleanupDiscordMedia(id string, now int64, remove func(string) error) error {
	if err := DB.Transaction(func(tx *gorm.DB) error {
		result := tx.Model(&DiscordMedia{}).Where("id = ? AND site_user_id = 0 AND expires_at > 0 AND expires_at <= ? AND active_until <= ? AND cleaned_at = 0", id, now, now).
			UpdateColumn("version", gorm.Expr("version + 1"))
		if result.Error != nil {
			return result.Error
		}
		if result.RowsAffected != 1 {
			return ErrDiscordMediaUnavailable
		}
		var media DiscordMedia
		if err := tx.First(&media, "id = ?", id).Error; err != nil {
			return err
		}
		if media.TaskID != "" {
			var tasks []Task
			if err := tx.Where("task_id = ?", media.TaskID).Find(&tasks).Error; err != nil {
				return err
			}
			for _, task := range tasks {
				if task.UserId != media.BillingUserID || task.PrivateData.DiscordMediaID != media.ID {
					return ErrDiscordMediaUnavailable
				}
				if task.VideoStorageDue > now {
					return ErrDiscordMediaUnavailable
				}
				task.PrivateData.ResultURL = ""
				task.PrivateData.VideoStorage = nil
				if err := tx.Model(&Task{}).Where("id = ?", task.ID).Updates(map[string]any{"private_data": task.PrivateData, "data": nil, "fail_reason": "", "video_storage_due": 0}).Error; err != nil {
					return err
				}
			}
		}
		if media.DeletedAt != 0 {
			return nil
		}
		return tx.Model(&DiscordMedia{}).Where("id = ?", id).Update("deleted_at", now).Error
	}); err != nil {
		return err
	}
	return DB.Transaction(func(tx *gorm.DB) error {
		if err := tx.Model(&DiscordMedia{}).Where("id = ? AND deleted_at > 0 AND cleaned_at = 0", id).
			UpdateColumn("version", gorm.Expr("version + 1")).Error; err != nil {
			return err
		}
		var media DiscordMedia
		if err := tx.First(&media, "id = ? AND deleted_at > 0 AND site_user_id = 0", id).Error; err != nil {
			return err
		}
		if media.CleanedAt != 0 {
			return nil
		}
		var files []DiscordMediaFile
		if err := tx.Where("media_id = ?", id).Find(&files).Error; err != nil {
			return err
		}
		for _, file := range files {
			if !DiscordMediaFilePath(&media, file.Path) {
				return ErrDiscordMediaUnavailable
			}
			if err := discordMediaFileUnreferenced(tx, &media, file.Path); err != nil {
				return err
			}
			if err := remove(filepath.FromSlash(file.Path)); err != nil {
				return err
			}
		}
		if media.TaskID != "" {
			if err := tx.Model(&VideoAsset{}).Where("user_id = ? AND task_id = ?", media.BillingUserID, media.TaskID).
				Updates(map[string]any{"deleted": true, "deleted_reason": "discord_expired"}).Error; err != nil {
				return err
			}
		}
		return tx.Model(&DiscordMedia{}).Where("id = ?", id).Update("cleaned_at", now).Error
	})
}

func discordMediaFileUnreferenced(tx *gorm.DB, media *DiscordMedia, path string) error {
	var count int64
	if err := tx.Model(&DiscordMediaFile{}).Where("path = ? AND media_id <> ?", path, media.ID).Count(&count).Error; err != nil {
		return err
	}
	if count != 0 {
		return ErrDiscordMediaReferenced
	}
	name := filepath.Base(path)
	if err := tx.Model(&VideoAsset{}).Where("user_id = ? AND file_name = ? AND deleted = ? AND task_id <> ?", media.BillingUserID, name, false, media.TaskID).Count(&count).Error; err != nil {
		return err
	}
	if count != 0 {
		return ErrDiscordMediaReferenced
	}
	// Studio payloads are text, but task private_data/data are native JSON on
	// MySQL/PostgreSQL. Read bounded batches instead of dialect-specific casts.
	if err := tx.Model(&StudioItem{}).Where("payload LIKE ?", "%"+name+"%").Count(&count).Error; err != nil {
		return err
	}
	if count != 0 {
		return ErrDiscordMediaReferenced
	}
	var after int64
	for {
		var tasks []Task
		if err := tx.Select("id", "user_id", "task_id", "private_data", "data", "fail_reason").Where("id > ?", after).Order("id").Limit(100).Find(&tasks).Error; err != nil {
			return err
		}
		if len(tasks) == 0 {
			return nil
		}
		for _, task := range tasks {
			after = task.ID
			if task.TaskID == media.TaskID && task.UserId == media.BillingUserID && task.PrivateData.DiscordMediaID == media.ID {
				continue
			}
			if strings.Contains(task.GetResultURL(), name) || strings.Contains(string(task.Data), name) || task.PrivateData.VideoStorage != nil && task.PrivateData.VideoStorage.FileName == name {
				return ErrDiscordMediaReferenced
			}
		}
	}
}
