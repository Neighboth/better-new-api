package model

import (
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"time"

	"gorm.io/gorm"
)

const (
	DeepgramAsyncJobPending = "pending"
	DeepgramAsyncJobSuccess = "success"
	DeepgramAsyncJobFailed  = "failed"
	DeepgramAsyncRetention  = 72 * time.Hour
)

// DeepgramAsyncJob is the gateway-owned correlation and authorization record
// for a Deepgram callback. Deepgram never receives a user-supplied callback
// URL; the gateway generates a capability URL and stores only hashed secrets.
type DeepgramAsyncJob struct {
	Id                 int64           `json:"-" gorm:"primaryKey;autoIncrement"`
	JobID              string          `json:"job_id" gorm:"type:varchar(64);uniqueIndex;not null"`
	UserId             int             `json:"-" gorm:"index;not null"`
	TokenId            int             `json:"-" gorm:"index"`
	ChannelId          int             `json:"-" gorm:"index"`
	ModelName          string          `json:"model_name" gorm:"type:varchar(191);index"`
	UpstreamRequestID  string          `json:"upstream_request_id" gorm:"type:varchar(128);index"`
	CallbackTokenHash  string          `json:"-" gorm:"type:varchar(128);index;not null"`
	CallbackSecretHash string          `json:"-" gorm:"type:varchar(128);not null"`
	Status             string          `json:"status" gorm:"type:varchar(20);index;not null"`
	Quota              int             `json:"quota" gorm:"not null;default:0"`
	ErrorCode          string          `json:"error_code,omitempty" gorm:"type:varchar(128)"`
	ErrorMessage       string          `json:"error_message,omitempty" gorm:"type:text"`
	Result             json.RawMessage `json:"result,omitempty" gorm:"size:33554432"`
	CreatedAt          int64           `json:"created_at" gorm:"bigint;index"`
	UpdatedAt          int64           `json:"updated_at" gorm:"bigint"`
	FinishedAt         int64           `json:"finished_at,omitempty" gorm:"bigint;index"`
}

func (DeepgramAsyncJob) TableName() string { return "deepgram_async_jobs" }

func CreateDeepgramAsyncJob(job *DeepgramAsyncJob) error {
	if job == nil {
		return errors.New("nil Deepgram async job")
	}
	now := time.Now().Unix()
	if job.CreatedAt == 0 {
		job.CreatedAt = now
	}
	job.UpdatedAt = now
	if job.Status == "" {
		job.Status = DeepgramAsyncJobPending
	}
	return DB.Create(job).Error
}

func GetDeepgramAsyncJobForUser(jobID string, userID int) (*DeepgramAsyncJob, error) {
	var job DeepgramAsyncJob
	err := DB.Where("job_id = ? AND user_id = ? AND created_at > ?", jobID, userID, time.Now().Add(-DeepgramAsyncRetention).Unix()).First(&job).Error
	if err != nil {
		return nil, err
	}
	return &job, nil
}

func DeepgramCallbackDigest(value string) string {
	sum := sha256.Sum256([]byte(value))
	return hex.EncodeToString(sum[:])
}

func GetDeepgramAsyncJobByCallbackToken(token string) (*DeepgramAsyncJob, error) {
	var job DeepgramAsyncJob
	hash := DeepgramCallbackDigest(token)
	err := DB.Omit("result").Where("callback_token_hash = ? AND created_at > ?", hash, time.Now().Add(-DeepgramAsyncRetention).Unix()).First(&job).Error
	if err != nil {
		return nil, err
	}
	return &job, nil
}

func (job *DeepgramAsyncJob) CheckCallbackSecret(secret string) bool {
	if job == nil || job.CallbackSecretHash == "" || secret == "" {
		return false
	}
	expected := []byte(job.CallbackSecretHash)
	actual := []byte(DeepgramCallbackDigest(secret))
	return subtle.ConstantTimeCompare(expected, actual) == 1
}

func DeleteExpiredDeepgramJobs(now time.Time) error {
	return DB.Where("created_at <= ?", now.Add(-DeepgramAsyncRetention).Unix()).Delete(&DeepgramAsyncJob{}).Error
}

func BindDeepgramRequestID(id int64, requestID string) error {
	tx := DB.Model(&DeepgramAsyncJob{}).Where("id = ? AND status = ? AND upstream_request_id = ?", id, DeepgramAsyncJobPending, "").Update("upstream_request_id", requestID)
	if tx.Error != nil {
		return tx.Error
	}
	if tx.RowsAffected != 1 {
		return gorm.ErrRecordNotFound
	}
	return nil
}

// CompleteDeepgramAsyncJob atomically transitions a pending job to a terminal
// state. Duplicate Deepgram retries read the existing terminal row instead.
func CompleteDeepgramAsyncJob(id int64, upstreamRequestID, status, errorCode, errorMessage string, result json.RawMessage) (bool, error) {
	now := time.Now().Unix()
	updates := map[string]any{
		"status":        status,
		"error_code":    errorCode,
		"error_message": errorMessage,
		"result":        result,
		"finished_at":   now,
		"updated_at":    now,
	}
	tx := DB.Model(&DeepgramAsyncJob{}).
		Where("id = ? AND status = ? AND upstream_request_id = ?", id, DeepgramAsyncJobPending, upstreamRequestID).
		Updates(updates)
	if tx.Error != nil {
		return false, tx.Error
	}
	return tx.RowsAffected == 1, nil
}
