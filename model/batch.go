package model

import (
	"errors"
	"strings"
	"time"
)

// BatchFile represents an uploaded input file or generated output/error file
// used by the OpenAI-compatible /v1/files and /v1/batches APIs.
type BatchFile struct {
	Id          string `json:"id" gorm:"type:varchar(64);primaryKey"`
	UserId      int    `json:"user_id" gorm:"index;not null"`
	TokenId     int    `json:"token_id" gorm:"index"`
	Filename    string `json:"filename" gorm:"type:varchar(255)"`
	Purpose     string `json:"purpose" gorm:"type:varchar(64);index"`
	Bytes       int64  `json:"bytes" gorm:"bigint"`
	StoragePath string `json:"-" gorm:"type:varchar(512)"`
	Status      string `json:"status" gorm:"type:varchar(32);index"`
	CreatedAt   int64  `json:"created_at" gorm:"bigint;index"`
}

// BatchJob tracks an asynchronous OpenAI-compatible /v1/batches job, supporting
// both native upstream batch forwarding (OpenAI, Anthropic, Gemini) and local
// asynchronous execution fallback for providers without a native batch API.
type BatchJob struct {
	Id                     string `json:"id" gorm:"type:varchar(64);primaryKey"`
	UserId                 int    `json:"user_id" gorm:"index;not null"`
	TokenId                int    `json:"token_id" gorm:"index"`
	TokenName              string `json:"token_name" gorm:"type:varchar(128)"`
	ChannelId              int    `json:"channel_id" gorm:"index"`
	GroupName              string `json:"group_name" gorm:"type:varchar(64)"`
	ModelName              string `json:"model_name" gorm:"type:varchar(255)"`
	Endpoint               string `json:"endpoint" gorm:"type:varchar(128)"`
	InputFileId            string `json:"input_file_id" gorm:"type:varchar(64);index"`
	OutputFileId           string `json:"output_file_id" gorm:"type:varchar(64)"`
	ErrorFileId            string `json:"error_file_id" gorm:"type:varchar(64)"`
	UpstreamBatchId        string `json:"upstream_batch_id" gorm:"type:varchar(128);index"`
	UpstreamInputFileId    string `json:"upstream_input_file_id" gorm:"type:varchar(128)"`
	UpstreamOutputFileId   string `json:"upstream_output_file_id" gorm:"type:varchar(128)"`
	UpstreamErrorFileId    string `json:"upstream_error_file_id" gorm:"type:varchar(128)"`
	ExecutionMode          string `json:"execution_mode" gorm:"type:varchar(32)"` // native_openai | native_anthropic | local_async
	Status                 string `json:"status" gorm:"type:varchar(32);index"`  // validating | in_progress | finalizing | completed | failed | expired | cancelling | cancelled
	CompletionWindow       string `json:"completion_window" gorm:"type:varchar(32)"`
	RequestCountsTotal     int    `json:"request_counts_total"`
	RequestCountsCompleted int    `json:"request_counts_completed"`
	RequestCountsFailed    int    `json:"request_counts_failed"`
	Metadata               string `json:"metadata" gorm:"type:text"`
	Errors                 string `json:"errors" gorm:"type:text"`
	QuotaCharged           int    `json:"quota_charged"`
	PromptTokens           int    `json:"prompt_tokens"`
	CompletionTokens       int    `json:"completion_tokens"`
	CreatedAt              int64  `json:"created_at" gorm:"bigint;index"`
	InProgressAt           int64  `json:"in_progress_at" gorm:"bigint"`
	ExpiresAt              int64  `json:"expires_at" gorm:"bigint"`
	FinalizingAt           int64  `json:"finalizing_at" gorm:"bigint"`
	CompletedAt            int64  `json:"completed_at" gorm:"bigint"`
	FailedAt               int64  `json:"failed_at" gorm:"bigint"`
	CancellingAt           int64  `json:"cancelling_at" gorm:"bigint"`
	CancelledAt            int64  `json:"cancelled_at" gorm:"bigint"`
	UpdatedAt              int64  `json:"updated_at" gorm:"bigint"`
}

func CreateBatchFile(f *BatchFile) error {
	if DB == nil || f == nil {
		return errors.New("database not initialized")
	}
	if f.CreatedAt == 0 {
		f.CreatedAt = time.Now().Unix()
	}
	if f.Status == "" {
		f.Status = "processed"
	}
	return DB.Create(f).Error
}

func GetBatchFileByIDForUser(id string, userId int) (*BatchFile, error) {
	if DB == nil {
		return nil, errors.New("database not initialized")
	}
	var f BatchFile
	err := DB.Where("id = ? AND user_id = ? AND status <> ?", strings.TrimSpace(id), userId, "deleted").First(&f).Error
	if err != nil {
		return nil, err
	}
	return &f, nil
}

func ListBatchFilesByUser(userId int, purpose string, limit int) ([]BatchFile, error) {
	if DB == nil {
		return nil, errors.New("database not initialized")
	}
	if limit <= 0 || limit > 1000 {
		limit = 200
	}
	q := DB.Where("user_id = ? AND status <> ?", userId, "deleted")
	if trimmed := strings.TrimSpace(purpose); trimmed != "" {
		q = q.Where("purpose = ?", trimmed)
	}
	var items []BatchFile
	err := q.Order("created_at desc").Limit(limit).Find(&items).Error
	return items, err
}

func DeleteBatchFileForUser(id string, userId int) (*BatchFile, error) {
	f, err := GetBatchFileByIDForUser(id, userId)
	if err != nil {
		return nil, err
	}
	if err := DB.Model(&BatchFile{}).Where("id = ? AND user_id = ?", f.Id, userId).Update("status", "deleted").Error; err != nil {
		return nil, err
	}
	f.Status = "deleted"
	return f, nil
}

func CreateBatchJob(job *BatchJob) error {
	if DB == nil || job == nil {
		return errors.New("database not initialized")
	}
	now := time.Now().Unix()
	if job.CreatedAt == 0 {
		job.CreatedAt = now
	}
	job.UpdatedAt = now
	return DB.Create(job).Error
}

func GetBatchJobByIDForUser(id string, userId int) (*BatchJob, error) {
	if DB == nil {
		return nil, errors.New("database not initialized")
	}
	var job BatchJob
	err := DB.Where("id = ? AND user_id = ?", strings.TrimSpace(id), userId).First(&job).Error
	if err != nil {
		return nil, err
	}
	return &job, nil
}

func SaveBatchJob(job *BatchJob) error {
	if DB == nil || job == nil {
		return errors.New("database not initialized")
	}
	job.UpdatedAt = time.Now().Unix()
	return DB.Save(job).Error
}

func ListBatchJobsByUser(userId int, afterID string, limit int) ([]BatchJob, bool, error) {
	if DB == nil {
		return nil, false, errors.New("database not initialized")
	}
	if limit <= 0 {
		limit = 20
	}
	if limit > 100 {
		limit = 100
	}
	q := DB.Where("user_id = ?", userId)
	if trimmed := strings.TrimSpace(afterID); trimmed != "" {
		var cursor BatchJob
		if err := DB.Select("created_at").Where("id = ? AND user_id = ?", trimmed, userId).First(&cursor).Error; err == nil && cursor.CreatedAt > 0 {
			q = q.Where("created_at < ? OR (created_at = ? AND id < ?)", cursor.CreatedAt, cursor.CreatedAt, trimmed)
		}
	}
	var items []BatchJob
	if err := q.Order("created_at desc, id desc").Limit(limit + 1).Find(&items).Error; err != nil {
		return nil, false, err
	}
	hasMore := false
	if len(items) > limit {
		hasMore = true
		items = items[:limit]
	}
	return items, hasMore, nil
}
