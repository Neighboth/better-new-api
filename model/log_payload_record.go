package model

import (
	"github.com/QuantumNous/new-api/common"

	"gorm.io/gorm/clause"
)

// LogPayloadRecord is the durable copy of a captured relay payload. The
// sharded files under uploads/log_payloads remain the fast path; this table
// keeps the payload inspector working after a container restart, on another
// gateway node, or when the uploads directory is not persistent.
type LogPayloadRecord struct {
	RequestId string `json:"request_id" gorm:"primaryKey;type:varchar(64)"`
	Payload   string `json:"payload"`
	CreatedAt int64  `json:"created_at" gorm:"index"`
}

func (LogPayloadRecord) TableName() string {
	return "log_payloads"
}

// SaveLogPayloadRecord stores or replaces the payload of one request.
func SaveLogPayloadRecord(requestId string, payload string, createdAt int64) bool {
	if DB == nil || requestId == "" || payload == "" {
		return false
	}
	record := LogPayloadRecord{
		RequestId: requestId,
		Payload:   payload,
		CreatedAt: createdAt,
	}
	err := DB.Clauses(clause.OnConflict{
		Columns:   []clause.Column{{Name: "request_id"}},
		DoUpdates: clause.AssignmentColumns([]string{"payload", "created_at"}),
	}).Create(&record).Error
	if err != nil {
		common.SysError("failed to persist log payload")
	}
	return err == nil
}

// GetLogPayloadRecord returns the stored payload JSON for one request.
func GetLogPayloadRecord(requestId string) (string, bool) {
	if DB == nil || requestId == "" {
		return "", false
	}
	// Find instead of First: a missing payload is an expected answer (old
	// logs), not an error worth logging on every inspector click.
	var records []LogPayloadRecord
	err := DB.Select("payload").
		Where("request_id = ?", requestId).
		Limit(1).
		Find(&records).Error
	if err != nil || len(records) == 0 || records[0].Payload == "" {
		return "", false
	}
	return records[0].Payload, true
}

// DeleteLogPayloadRecordsBefore drops payload rows older than the retention
// cutoff so the durable copy never grows without bound.
func DeleteLogPayloadRecordsBefore(cutoff int64) (int64, error) {
	if DB == nil {
		return 0, nil
	}
	res := DB.Where("created_at < ?", cutoff).Delete(&LogPayloadRecord{})
	return res.RowsAffected, res.Error
}
