package model

import (
	"errors"
	"time"

	"github.com/QuantumNous/new-api/common"
	"gorm.io/gorm"
)

var ErrVideoStorageQuotaExceeded = errors.New("video storage quota exceeded")

// VideoAsset tracks one server-stored media file bound to a task.
// Rows are kept even after deletion (Deleted=true) so the audit trail and
// the quota accounting of what happened in the past stay consistent;
// deleted files of deleted tasks are garbage-collected by the expiry sweeper.
type VideoAsset struct {
	ID            int64  `json:"id" gorm:"primaryKey;autoIncrement"`
	UserId        int    `json:"user_id" gorm:"index;not null"`
	TaskId        string `json:"task_id" gorm:"size:64;index;not null"`
	FileName      string `json:"-" gorm:"size:255;not null"`
	Size          int64  `json:"size" gorm:"not null"`
	Kind          string `json:"kind" gorm:"size:16;not null;default:'video';index"`
	CreatedAt     int64  `json:"created_at" gorm:"index;not null"`
	ExpiresAt     int64  `json:"expires_at" gorm:"index;not null"`
	WarnSent      bool   `json:"warn_sent" gorm:"not null;default:false"`
	Deleted       bool   `json:"deleted" gorm:"not null;default:false;index"`
	DeletedReason string `json:"deleted_reason,omitempty" gorm:"size:32"`
}

func (VideoAsset) TableName() string { return "video_assets" }

func ActiveVideoStorageBytes(userID int) (int64, error) {
	return activeVideoStorageBytes(DB, userID)
}

func activeVideoStorageBytes(db *gorm.DB, userID int) (int64, error) {
	var total int64
	err := db.Model(&VideoAsset{}).
		Where("user_id = ? AND deleted = ?", userID, false).
		Select("COALESCE(SUM(size), 0)").
		Scan(&total).Error
	if err != nil {
		return 0, err
	}
	return total, nil
}

// Serialize the final byte count and insert on the owner, after the network
// and watermark steps. A preflight alone cannot account for competing jobs.
func (a *VideoAsset) checkQuota(tx *gorm.DB, limit int64) error {
	if a.UserId <= 0 || a.Size <= 0 || a.FileName == "" || limit <= 0 {
		return gorm.ErrInvalidData
	}
	var user User
	if err := lockForUpdate(tx).Select("id", "role").First(&user, a.UserId).Error; err != nil {
		return err
	}
	if user.Role >= common.RoleAdminUser {
		return nil
	}
	used, err := activeVideoStorageBytes(tx, a.UserId)
	if err != nil {
		return err
	}
	if used < 0 || used > limit || a.Size > limit-used {
		return ErrVideoStorageQuotaExceeded
	}
	return nil
}

func (a *VideoAsset) Record(limit int64) error {
	return DB.Transaction(func(tx *gorm.DB) error {
		if err := a.checkQuota(tx, limit); err != nil {
			return err
		}
		return tx.Create(a).Error
	})
}

// VideoStorageResult is the public projection; never copy a provider payload
// into Task.Data while a storage job owns the result.
type VideoStorageResult struct {
	ID       string            `json:"id"`
	Status   string            `json:"status"`
	Progress int               `json:"progress"`
	Duration int               `json:"duration,omitempty"`
	Output   map[string]string `json:"output,omitempty"`
	Error    string            `json:"error,omitempty"`
}

// Only a pending job has an authenticated, encrypted source. Never persist
// raw download URLs, proxy credentials or internal error messages here.
type VideoStorageJob struct {
	Source           []byte `json:"source,omitempty"`
	RouteHash        string `json:"route_hash,omitempty"`
	FileName         string `json:"file_name,omitempty"`
	CompletionTokens int    `json:"completion_tokens,omitempty"`
	TotalTokens      int    `json:"total_tokens,omitempty"`
	Attempts         int    `json:"attempts"`
	LastStage        string `json:"last_stage,omitempty"`
	LastHTTP         int    `json:"last_http,omitempty"`
}

// ClaimVideoStorage fences both stale provider polls and expired workers. On
// takeover the new lease is strictly later than the expired one.
func (t *Task) ClaimVideoStorage(job VideoStorageJob, until int64) (bool, error) {
	now := time.Now().Unix()
	if t.ID <= 0 || t.UserId <= 0 || t.TaskID == "" || len(job.Source) == 0 || until <= now || t.Status == TaskStatusSuccess || t.Status == TaskStatusFailure {
		return false, gorm.ErrInvalidData
	}
	if active, err := DiscordMediaStorageActive(t.PrivateData.DiscordMediaID); err != nil {
		return false, err
	} else if !active {
		return false, nil
	}
	if t.VideoStorageDue > now {
		return false, nil
	}
	previous, due := t.Status, t.VideoStorageDue
	claimed := *t
	claimed.PrivateData.VideoStorage = &job
	claimed.PrivateData.ResultURL = ""
	claimed.FailReason, claimed.FinishTime = "", 0
	claimed.VideoStorageDue = until
	claimed.Status, claimed.Progress = TaskStatusInProgress, "99%"
	result := DB.Model(&claimed).Where("user_id = ? AND channel_id = ? AND status = ? AND video_storage_due = ?", t.UserId, t.ChannelId, previous, due).
		Select("private_data", "video_storage_due", "data", "status", "progress", "fail_reason", "finish_time").Updates(&claimed)
	if result.Error != nil || result.RowsAffected != 1 {
		return false, result.Error
	}
	*t = claimed
	return true, nil
}

type videoCommit struct {
	lease int64
	asset *VideoAsset
	limit int64
}

// FinishVideoStorage also handles deferral. A successful job, its active
// asset and its window settlement must all commit or all roll back.
func (t *Task) FinishVideoStorage(lease int64, asset *VideoAsset, limit int64) (bool, error) {
	if t.ID <= 0 || lease <= 0 || t.PrivateData.VideoStorage == nil || lease <= time.Now().Unix() {
		return false, gorm.ErrInvalidData
	}
	if asset != nil {
		if t.Status != TaskStatusSuccess || asset.UserId != t.UserId || asset.TaskId != t.TaskID || asset.FileName != t.PrivateData.VideoStorage.FileName || t.PrivateData.ResultURL == "" {
			return false, gorm.ErrInvalidData
		}
	} else if t.PrivateData.ResultURL != "" || t.Status != TaskStatusFailure && !(t.Status == TaskStatusInProgress && t.VideoStorageDue > 0 && t.VideoStorageDue != lease) {
		return false, gorm.ErrInvalidData
	}
	if active, err := DiscordMediaStorageActive(t.PrivateData.DiscordMediaID); err != nil {
		return false, err
	} else if !active {
		return false, nil
	}
	finished := *t
	if finished.Status != TaskStatusInProgress {
		finished.VideoStorageDue = 0
		job := t.PrivateData.VideoStorage
		finished.PrivateData.VideoStorage = &VideoStorageJob{Attempts: job.Attempts, LastStage: job.LastStage, LastHTTP: job.LastHTTP}
	}
	won, err := finished.updateWithStatus(TaskStatusInProgress, false, videoCommit{lease, asset, limit})
	if won && err == nil {
		*t = finished
	}
	return won, err
}

func ActiveVideoStorageCount(userID int) (int64, error) {
	var count int64
	err := DB.Model(&VideoAsset{}).
		Where("user_id = ? AND deleted = ?", userID, false).
		Count(&count).Error
	return count, err
}
