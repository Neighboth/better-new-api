package model

import (
	"bytes"
	"database/sql/driver"
	"encoding/json"
	"errors"
	"slices"
	"strconv"
	"strings"
	"time"

	"gorm.io/gorm"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	commonRelay "github.com/QuantumNous/new-api/relay/common"
	"github.com/QuantumNous/new-api/relaykit/dto"
)

type TaskStatus string

func (t TaskStatus) ToVideoStatus() string {
	var status string
	switch t {
	case TaskStatusNotStart, TaskStatusQueued, TaskStatusSubmitted:
		status = dto.VideoStatusQueued
	case TaskStatusInProgress:
		status = dto.VideoStatusInProgress
	case TaskStatusSuccess:
		status = dto.VideoStatusCompleted
	case TaskStatusFailure:
		status = dto.VideoStatusFailed
	default:
		status = dto.VideoStatusUnknown // Default fallback
	}
	return status
}

const (
	TaskStatusNotStart   TaskStatus = "NOT_START"
	TaskStatusSubmitted             = "SUBMITTED"
	TaskStatusQueued                = "QUEUED"
	TaskStatusInProgress            = "IN_PROGRESS"
	TaskStatusFailure               = "FAILURE"
	TaskStatusSuccess               = "SUCCESS"
	TaskStatusUnknown               = "UNKNOWN"
)

// TaskRefundLegacyCutoff separates tasks created before timeout refunds were
// introduced. Those legacy tasks are failed without an automatic refund.
const TaskRefundLegacyCutoff int64 = 1771718400 // 2026-02-22 00:00:00 UTC

type Task struct {
	ID        int64                 `json:"id" gorm:"primary_key;AUTO_INCREMENT"`
	CreatedAt int64                 `json:"created_at" gorm:"index"`
	UpdatedAt int64                 `json:"updated_at"`
	TaskID    string                `json:"task_id" gorm:"type:varchar(191);index"` // 第三方id，不一定有/ song id\ Task id
	Platform  constant.TaskPlatform `json:"platform" gorm:"type:varchar(30);index"` // 平台
	UserId    int                   `json:"user_id" gorm:"index"`
	Group     string                `json:"group" gorm:"type:varchar(50)"` // 修正计费用
	ChannelId int                   `json:"channel_id" gorm:"index"`
	Quota     int                   `json:"quota"`
	// RefundPending is durable evidence that a held wallet task reached a
	// refundable terminal state but its accounting has not finished yet.
	RefundPending bool `json:"-" gorm:"not null;default:false;index"`
	// Zero during generation and after completion. Otherwise the earliest
	// retry time, or the expiry of the current storage worker's lease.
	VideoStorageDue int64      `json:"-" gorm:"not null;default:0;index"`
	Action          string     `json:"action" gorm:"type:varchar(40);index"` // 任务类型, song, lyrics, description-mode
	Status          TaskStatus `json:"status" gorm:"type:varchar(20);index"` // 任务状态
	FailReason      string     `json:"fail_reason"`
	SubmitTime      int64      `json:"submit_time" gorm:"index"`
	StartTime       int64      `json:"start_time" gorm:"index"`
	FinishTime      int64      `json:"finish_time" gorm:"index"`
	Progress        string     `json:"progress" gorm:"type:varchar(20);index"`
	Properties      Properties `json:"properties" gorm:"type:json"`
	Username        string     `json:"username,omitempty" gorm:"-"`
	// 禁止返回给用户，内部可能包含key等隐私信息
	PrivateData TaskPrivateData `json:"-" gorm:"column:private_data;type:json"`
	WindowUsage *WindowUsage    `json:"-" gorm:"-"` // provider counters for a terminal CAS only
	Data        json.RawMessage `json:"data" gorm:"type:json"`
}

func (t *Task) SetData(data any) {
	b, _ := common.Marshal(data)
	t.Data = json.RawMessage(b)
}

func (t *Task) GetData(v any) error {
	return common.Unmarshal(t.Data, &v)
}

type Properties struct {
	Input             string `json:"input"`
	UpstreamModelName string `json:"upstream_model_name,omitempty"`
	OriginModelName   string `json:"origin_model_name,omitempty"`
}

func (m *Properties) Scan(val interface{}) error {
	bytesValue, _ := val.([]byte)
	if len(bytesValue) == 0 {
		*m = Properties{}
		return nil
	}
	return common.Unmarshal(bytesValue, m)
}

func (m Properties) Value() (driver.Value, error) {
	if m == (Properties{}) {
		return nil, nil
	}
	return common.Marshal(m)
}

type TaskPrivateData struct {
	DiscordMediaID        string           `json:"discord_media_id,omitempty"`
	VideoStorage          *VideoStorageJob `json:"video_storage,omitempty"`
	ModelWindows          []ModelWindow    `json:"model_windows,omitempty"`
	WindowGroup           string           `json:"window_group,omitempty"`
	Key                   string           `json:"key,omitempty"`
	WalletHoldID          string           `json:"wallet_hold_id,omitempty"`
	WalletHoldNeedsReview bool             `json:"wallet_hold_needs_review,omitempty"`
	UpstreamTaskID        string           `json:"upstream_task_id,omitempty"` // 上游真实 task ID
	ResultURL             string           `json:"result_url,omitempty"`       // 任务成功后的结果 URL（视频地址等）
	// Queued submissions: the submitted HTTP request body is parked here while the
	// task waits for a free Aepi slot; the admitter replays it to the adapter.
	EnqueuedRequest     json.RawMessage `json:"enqueued_request,omitempty"`
	EnqueuedContentType string          `json:"enqueued_content_type,omitempty"`
	AttemptCount        int             `json:"attempt_count,omitempty"`
	NextAttemptAt       int64           `json:"next_attempt_at,omitempty"`
	EnqueuedAt          int64           `json:"enqueued_at,omitempty"`
	// 计费上下文：用于异步退款/差额结算（轮询阶段读取）
	BillingSource   string              `json:"billing_source,omitempty"`   // "wallet" 或 "subscription"
	SubscriptionId  int                 `json:"subscription_id,omitempty"`  // 订阅 ID，用于订阅退款
	TokenId         int                 `json:"token_id,omitempty"`         // 令牌 ID，用于令牌额度退款
	NodeName        string              `json:"node_name,omitempty"`        // 发起任务的节点名，轮询结算阶段据此归属日志而非最后查询节点
	ReferralQuota   int                 `json:"referral_quota,omitempty"`   // 异步任务从邀请奖励余额扣减的真实额度，失败退款时原路退回邀请奖励
	ReferralDisplay int64               `json:"referral_display,omitempty"` // 异步任务从邀请奖励余额扣减的展示额度，失败退款时原路恢复
	BillingContext  *TaskBillingContext `json:"billing_context,omitempty"`  // 计费参数快照（用于轮询阶段重新计算）
}

// TaskBillingContext 记录任务提交时的计费参数，以便轮询阶段可以重新计算额度。
type TaskBillingContext struct {
	VideoResolution string             `json:"video_resolution,omitempty"`
	VideoSeconds    int                `json:"video_seconds,omitempty"`
	ModelPrice      float64            `json:"model_price,omitempty"`       // 模型单价
	GroupRatio      float64            `json:"group_ratio,omitempty"`       // 分组倍率
	ModelRatio      float64            `json:"model_ratio,omitempty"`       // 模型倍率
	OtherRatios     map[string]float64 `json:"other_ratios,omitempty"`      // 附加倍率（时长、分辨率等）
	OriginModelName string             `json:"origin_model_name,omitempty"` // 模型名称，必须为OriginModelName
	PerCallBilling  bool               `json:"per_call_billing,omitempty"`  // 按次计费：跳过轮询阶段的差额结算
}

// GetUpstreamTaskID 获取上游真实 task ID（用于与 provider 通信）
// 旧数据没有 UpstreamTaskID 时，TaskID 本身就是上游 ID
func (t *Task) GetUpstreamTaskID() string {
	if t.PrivateData.UpstreamTaskID != "" {
		return t.PrivateData.UpstreamTaskID
	}
	return t.TaskID
}

// GetResultURL 获取任务结果 URL（视频地址等）
// 新数据存在 PrivateData.ResultURL 中；旧数据回退到 FailReason（历史兼容）。
// 只有任务成功时 FailReason 才可能保存结果地址；失败任务里的
// FailReason 往往是上游错误文本（例如 PipelineStatus::...），不能当成视频。
func (t *Task) GetResultURL() string {
	if t.Status != TaskStatusSuccess {
		return ""
	}
	if t.PrivateData.ResultURL != "" {
		return t.PrivateData.ResultURL
	}
	if t.PrivateData.VideoStorage != nil {
		return ""
	}
	return t.FailReason
}

// GenerateTaskID 生成对外暴露的 task_xxxx 格式 ID
func GenerateTaskID() string {
	key, _ := common.GenerateRandomCharsKey(32)
	return "task_" + key
}

func (p *TaskPrivateData) Scan(val interface{}) error {
	bytesValue, _ := val.([]byte)
	if len(bytesValue) == 0 {
		return nil
	}
	return common.Unmarshal(bytesValue, p)
}

func (p TaskPrivateData) Value() (driver.Value, error) {
	if p.DiscordMediaID == "" && p.VideoStorage == nil && len(p.ModelWindows) == 0 && p.WindowGroup == "" && p.Key == "" && p.WalletHoldID == "" && !p.WalletHoldNeedsReview &&
		p.UpstreamTaskID == "" && p.ResultURL == "" && p.BillingSource == "" &&
		p.SubscriptionId == 0 && p.ReferralQuota == 0 && p.TokenId == 0 && p.NodeName == "" && p.BillingContext == nil &&
		len(p.EnqueuedRequest) == 0 && p.EnqueuedContentType == "" &&
		p.AttemptCount == 0 && p.NextAttemptAt == 0 && p.EnqueuedAt == 0 {
		return nil, nil
	}
	return common.Marshal(p)
}

// SyncTaskQueryParams 用于包含所有搜索条件的结构体，可以根据需求添加更多字段
type SyncTaskQueryParams struct {
	Platform       constant.TaskPlatform
	ChannelID      string
	TaskID         string
	UserID         string
	Action         string
	Status         string
	StartTimestamp int64
	EndTimestamp   int64
	UserIDs        []int
}

func InitTask(platform constant.TaskPlatform, relayInfo *commonRelay.RelayInfo) *Task {
	properties := Properties{}
	privateData := TaskPrivateData{}
	if relayInfo != nil && relayInfo.ChannelMeta != nil {
		if relayInfo.ChannelMeta.ChannelType == constant.ChannelTypeGemini ||
			relayInfo.ChannelMeta.ChannelType == constant.ChannelTypeVertexAi {
			privateData.Key = relayInfo.ChannelMeta.ApiKey
		}
		if relayInfo.UpstreamModelName != "" {
			properties.UpstreamModelName = relayInfo.UpstreamModelName
		}
		// The task history and usage logs must identify the model the client
		// chose. A configured fallback may have served the task, but that is
		// stored in BillingContext / UpstreamModelName for accounting.
		originModelName := relayInfo.RequestedModelName
		if originModelName == "" {
			originModelName = relayInfo.OriginModelName
		}
		if originModelName != "" {
			properties.OriginModelName = originModelName
		}
	}

	// 使用预生成的公开 ID（如果有），否则新生成
	taskID := ""
	if relayInfo.TaskRelayInfo != nil && relayInfo.TaskRelayInfo.PublicTaskID != "" {
		taskID = relayInfo.TaskRelayInfo.PublicTaskID
	} else {
		taskID = GenerateTaskID()
	}

	t := &Task{
		TaskID:      taskID,
		UserId:      relayInfo.UserId,
		Group:       relayInfo.UsingGroup,
		SubmitTime:  time.Now().Unix(),
		Status:      TaskStatusNotStart,
		Progress:    "0%",
		ChannelId:   relayInfo.ChannelId,
		Platform:    platform,
		Properties:  properties,
		PrivateData: privateData,
	}
	return t
}

func TaskGetAllUserTask(userId int, startIdx int, num int, queryParams SyncTaskQueryParams) []*Task {
	var tasks []*Task
	var err error

	// 初始化查询构建器
	query := DB.Where("user_id = ?", userId)

	if queryParams.TaskID != "" {
		query = query.Where("task_id = ?", queryParams.TaskID)
	}
	if queryParams.Action != "" {
		query = query.Where("action = ?", queryParams.Action)
	}
	if queryParams.Status != "" {
		query = query.Where("status = ?", queryParams.Status)
	}
	if queryParams.Platform != "" {
		query = query.Where("platform = ?", queryParams.Platform)
	}
	if queryParams.StartTimestamp != 0 {
		// 假设您已将前端传来的时间戳转换为数据库所需的时间格式，并处理了时间戳的验证和解析
		query = query.Where("submit_time >= ?", queryParams.StartTimestamp)
	}
	if queryParams.EndTimestamp != 0 {
		query = query.Where("submit_time <= ?", queryParams.EndTimestamp)
	}

	// 获取数据
	err = query.Omit("channel_id").Order("id desc").Limit(num).Offset(startIdx).Find(&tasks).Error
	if err != nil {
		return nil
	}

	return tasks
}

func TaskGetAllTasks(startIdx int, num int, queryParams SyncTaskQueryParams) []*Task {
	var tasks []*Task
	var err error

	// 初始化查询构建器
	query := DB

	// 添加过滤条件
	if queryParams.ChannelID != "" {
		query = query.Where("channel_id = ?", queryParams.ChannelID)
	}
	if queryParams.Platform != "" {
		query = query.Where("platform = ?", queryParams.Platform)
	}
	if queryParams.UserID != "" {
		query = query.Where("user_id = ?", queryParams.UserID)
	}
	if len(queryParams.UserIDs) != 0 {
		query = query.Where("user_id in (?)", queryParams.UserIDs)
	}
	if queryParams.TaskID != "" {
		query = query.Where("task_id = ?", queryParams.TaskID)
	}
	if queryParams.Action != "" {
		query = query.Where("action = ?", queryParams.Action)
	}
	if queryParams.Status != "" {
		query = query.Where("status = ?", queryParams.Status)
	}
	if queryParams.StartTimestamp != 0 {
		query = query.Where("submit_time >= ?", queryParams.StartTimestamp)
	}
	if queryParams.EndTimestamp != 0 {
		query = query.Where("submit_time <= ?", queryParams.EndTimestamp)
	}

	// 获取数据
	err = query.Order("id desc").Limit(num).Offset(startIdx).Find(&tasks).Error
	if err != nil {
		return nil
	}

	return tasks
}

// Aepi capacity placeholders have no channel until admission commits. Even
// while claimed, only the dispatcher may expire or transition them.
func pollableTasks(db *gorm.DB) *gorm.DB {
	return db.Where("video_storage_due <= ?", time.Now().Unix()).
		Where("NOT (platform = ? AND channel_id = 0 AND status IN ?)", strconv.Itoa(constant.ChannelTypeAepi), []TaskStatus{TaskStatusQueued, TaskStatusInProgress})
}

func GetTimedOutUnfinishedTasks(cutoffUnix int64, limit int) []*Task {
	var tasks []*Task
	err := pollableTasks(DB).Where("progress != ?", "100%").
		Where("video_storage_due = ?", 0).
		Where("status NOT IN ?", []string{TaskStatusFailure, TaskStatusSuccess}).
		Where("submit_time < ?", cutoffUnix).
		Order("submit_time").
		Limit(limit).
		Find(&tasks).Error
	if err != nil {
		return nil
	}
	return tasks
}

func GetAllUnFinishSyncTasks(limit int) []*Task {
	var tasks []*Task
	var err error
	err = pollableTasks(DB).Where("progress != ?", "100%").
		Where("status != ?", TaskStatusFailure).
		Where("status != ?", TaskStatusSuccess).
		Limit(limit).Order("id").Find(&tasks).Error
	if err != nil {
		return nil
	}
	return tasks
}

// HasUnfinishedSyncTasks reports whether at least one async (Suno/video) task is
// still in progress. It is a cheap existence check (LIMIT 1) used to decide
// whether the async_task_poll system task needs to run; when no task is pending
// the scheduler skips creating a row entirely.
func HasUnfinishedSyncTasks() bool {
	var id int64
	err := pollableTasks(DB.Model(&Task{})).
		Where("progress != ?", "100%").
		Where("status != ?", TaskStatusFailure).
		Where("status != ?", TaskStatusSuccess).
		Limit(1).
		Pluck("id", &id).Error
	return err == nil && id != 0
}

func GetByTaskId(userId int, taskId string) (*Task, bool, error) {
	if taskId == "" {
		return nil, false, nil
	}
	var task *Task
	var err error
	err = DB.Where("user_id = ? and task_id = ?", userId, taskId).
		First(&task).Error
	exist, err := RecordExist(err)
	if err != nil {
		return nil, false, err
	}
	return task, exist, err
}

func GetByTaskIds(userId int, taskIds []any) ([]*Task, error) {
	if len(taskIds) == 0 {
		return nil, nil
	}
	var task []*Task
	var err error
	err = DB.Where("user_id = ? and task_id in (?)", userId, taskIds).
		Find(&task).Error
	if err != nil {
		return nil, err
	}
	return task, nil
}

func (Task *Task) Insert() error {
	var err error
	err = DB.Create(Task).Error
	return err
}

// AdmitTask transfers the upstream result and reservation together. Never
// leave two pollable rows able to reconcile the same submission.
func (queued *Task) AdmitTask(job *Task) error {
	if queued.ID <= 0 || queued.UserId != job.UserId || queued.TaskID != job.TaskID || job.ChannelId <= 0 || job.PrivateData.UpstreamTaskID == "" {
		return gorm.ErrInvalidData
	}
	result := DB.Model(&Task{}).Where("id = ? AND user_id = ? AND task_id = ? AND channel_id = 0 AND status = ?", queued.ID, job.UserId, job.TaskID, TaskStatusInProgress).
		Select("*").Omit("id", "created_at").Updates(job)
	if result.Error != nil {
		return result.Error
	}
	if result.RowsAffected != 1 {
		return gorm.ErrRecordNotFound
	}
	return nil
}

type taskSnapshot struct {
	Status     TaskStatus
	Progress   string
	StartTime  int64
	FinishTime int64
	FailReason string
	ResultURL  string
	Data       json.RawMessage
}

func (s taskSnapshot) Equal(other taskSnapshot) bool {
	return s.Status == other.Status &&
		s.Progress == other.Progress &&
		s.StartTime == other.StartTime &&
		s.FinishTime == other.FinishTime &&
		s.FailReason == other.FailReason &&
		s.ResultURL == other.ResultURL &&
		bytes.Equal(s.Data, other.Data)
}

func (t *Task) Snapshot() taskSnapshot {
	return taskSnapshot{
		Status:     t.Status,
		Progress:   t.Progress,
		StartTime:  t.StartTime,
		FinishTime: t.FinishTime,
		FailReason: t.FailReason,
		ResultURL:  t.PrivateData.ResultURL,
		Data:       t.Data,
	}
}

func (Task *Task) Update() error {
	var err error
	err = DB.Save(Task).Error
	return err
}

// UpdatePrivateData persists the task's private billing bookkeeping (for
// example the referral share that a refund has already restored).
func (t *Task) UpdatePrivateData() error {
	if t == nil || t.ID <= 0 {
		return nil
	}
	return DB.Model(&Task{}).Where("id = ?", t.ID).Update("private_data", t.PrivateData).Error
}

func (t *Task) UpdateQuota() error {
	if t.ID <= 0 {
		return gorm.ErrInvalidData
	}
	result := DB.Model(t).Update("quota", t.Quota)
	if result.Error != nil {
		return result.Error
	}
	if result.RowsAffected != 1 {
		return gorm.ErrRecordNotFound
	}
	return nil
}

// UpdateWithStatus performs a conditional UPDATE guarded by fromStatus (CAS).
// Returns (true, nil) if this caller won the update, (false, nil) if
// another process already moved the task out of fromStatus. MySQL commonly
// reports changed rows rather than matched rows, so a same-value no-op update
// can also return false even when the status predicate still matched.
//
// Uses Model().Select("*").Updates() instead of Save() because GORM's Save
// falls back to INSERT ON CONFLICT when the WHERE-guarded UPDATE matches
// zero rows, which silently bypasses the CAS guard.
func (t *Task) UpdateWithStatus(fromStatus TaskStatus) (bool, error) {
	return t.updateWithStatus(fromStatus, false, videoCommit{})
}

// UpdateLegacyTimeoutWithStatus retains the existing policy of clearing the
// quota for old timed-out tasks that must not receive an automatic refund.
func (t *Task) UpdateLegacyTimeoutWithStatus(fromStatus TaskStatus) (bool, error) {
	return t.updateWithStatus(fromStatus, true, videoCommit{})
}

func (t *Task) updateWithStatus(fromStatus TaskStatus, updateQuota bool, video videoCommit) (bool, error) {
	setRefundIntent := fromStatus != TaskStatusFailure && t.Status == TaskStatusFailure && t.RefundPending
	settleWindows := len(t.PrivateData.ModelWindows) > 0 && fromStatus != TaskStatusSuccess && fromStatus != TaskStatusFailure && (t.Status == TaskStatusSuccess || t.Status == TaskStatusFailure)
	if !setRefundIntent && !settleWindows && video.asset == nil {
		return t.updateWithStatusDB(DB, fromStatus, updateQuota, video.lease)
	}
	// A root reconciliation and this transition must serialize on the same
	// user/hold locks: a refund intent cannot be created after its hold closes.
	if setRefundIntent && t.PrivateData.WalletHoldID == "" {
		return false, errors.New("task refund intent requires a wallet hold")
	}
	var won bool
	err := DB.Transaction(func(tx *gorm.DB) error {
		if video.asset != nil {
			if err := video.asset.checkQuota(tx, video.limit); err != nil {
				return err
			}
		}
		if setRefundIntent {
			var user User
			if err := lockForUpdate(tx).Select("id").First(&user, t.UserId).Error; err != nil {
				return err
			}
			var hold WalletTransferHold
			if err := lockForUpdate(tx).Where("id = ? AND user_id = ?", t.PrivateData.WalletHoldID, t.UserId).First(&hold).Error; err != nil {
				return err
			}
			if hold.State != "open" {
				var current Task
				if err := tx.Select("id", "status").First(&current, t.ID).Error; err != nil {
					return err
				}
				if current.Status != fromStatus {
					return nil // a different poller already won the status CAS
				}
				return errors.New("task refund intent requires an open wallet hold")
			}
		}
		var err error
		won, err = t.updateWithStatusDB(tx, fromStatus, updateQuota, video.lease)
		if err != nil || !won {
			return err
		}
		if video.asset != nil {
			if err := tx.Create(video.asset).Error; err != nil {
				return err
			}
		}
		if !settleWindows {
			return nil
		}
		// Replayed tasks may add fallback selectors after the original ones.
		entries := slices.Clone(t.PrivateData.ModelWindows)
		slices.SortFunc(entries, func(a, b ModelWindow) int { return strings.Compare(a.RuleID, b.RuleID) })
		for i, entry := range entries {
			if entry.UserID != t.UserId || entry.RuleID == "" || entry.ResetAt <= 0 || entry.Requests != 1 || min(entry.Input, entry.Output, entry.Total) < 0 || (i > 0 && entry.RuleID == entries[i-1].RuleID) {
				return errors.New("invalid task quota reservation")
			}
			// An accepted job always costs one request, even on failure.
			entries[i].Requests = 0
		}
		return settleModelWindows(tx, entries, t.Status == TaskStatusSuccess, t.WindowUsage)
	})
	return won && err == nil, err
}

func (t *Task) updateWithStatusDB(db *gorm.DB, fromStatus TaskStatus, updateQuota bool, lease int64) (bool, error) {
	query := db.Model(t).Where("status = ? AND video_storage_due = ?", fromStatus, lease).Select("*")
	omits := make([]string, 0, 2)
	if !updateQuota {
		omits = append(omits, "quota")
	}
	// Only the first failure transition may set the refund intent. A stale
	// poller must never clear it after an accounting transaction has started.
	if fromStatus == TaskStatusFailure || t.Status != TaskStatusFailure || !t.RefundPending {
		omits = append(omits, "refund_pending")
	}
	if len(omits) > 0 {
		query = query.Omit(omits...)
	}
	result := query.Updates(t)
	if result.Error != nil {
		return false, result.Error
	}
	return result.RowsAffected > 0, nil
}

// TaskBulkUpdateByID marks unfinished tasks for which polling cannot proceed.
// It must not overwrite an already-terminal result or perform accounting;
// billing transitions require Task.UpdateWithStatus and explicit settlement.
func TaskBulkUpdateByID(ids []int64, params map[string]any) error {
	if len(ids) == 0 {
		return nil
	}
	return DB.Model(&Task{}).
		Where("video_storage_due = ?", 0).
		Where("id in (?) AND status NOT IN ?", ids, []TaskStatus{TaskStatusSuccess, TaskStatusFailure}).
		Updates(params).Error
}

type TaskQuotaUsage struct {
	Mode  string  `json:"mode"`
	Count float64 `json:"count"`
}

// TaskCountAllTasks returns total tasks that match the given query params (admin usage)
func TaskCountAllTasks(queryParams SyncTaskQueryParams) int64 {
	var total int64
	query := DB.Model(&Task{})
	if queryParams.ChannelID != "" {
		query = query.Where("channel_id = ?", queryParams.ChannelID)
	}
	if queryParams.Platform != "" {
		query = query.Where("platform = ?", queryParams.Platform)
	}
	if queryParams.UserID != "" {
		query = query.Where("user_id = ?", queryParams.UserID)
	}
	if len(queryParams.UserIDs) != 0 {
		query = query.Where("user_id in (?)", queryParams.UserIDs)
	}
	if queryParams.TaskID != "" {
		query = query.Where("task_id = ?", queryParams.TaskID)
	}
	if queryParams.Action != "" {
		query = query.Where("action = ?", queryParams.Action)
	}
	if queryParams.Status != "" {
		query = query.Where("status = ?", queryParams.Status)
	}
	if queryParams.StartTimestamp != 0 {
		query = query.Where("submit_time >= ?", queryParams.StartTimestamp)
	}
	if queryParams.EndTimestamp != 0 {
		query = query.Where("submit_time <= ?", queryParams.EndTimestamp)
	}
	_ = query.Count(&total).Error
	return total
}

// TaskCountAllUserTask returns total tasks for given user
func TaskCountAllUserTask(userId int, queryParams SyncTaskQueryParams) int64 {
	var total int64
	query := DB.Model(&Task{}).Where("user_id = ?", userId)
	if queryParams.TaskID != "" {
		query = query.Where("task_id = ?", queryParams.TaskID)
	}
	if queryParams.Action != "" {
		query = query.Where("action = ?", queryParams.Action)
	}
	if queryParams.Status != "" {
		query = query.Where("status = ?", queryParams.Status)
	}
	if queryParams.Platform != "" {
		query = query.Where("platform = ?", queryParams.Platform)
	}
	if queryParams.StartTimestamp != 0 {
		query = query.Where("submit_time >= ?", queryParams.StartTimestamp)
	}
	if queryParams.EndTimestamp != 0 {
		query = query.Where("submit_time <= ?", queryParams.EndTimestamp)
	}
	_ = query.Count(&total).Error
	return total
}
func (t *Task) ToOpenAIVideo() *dto.OpenAIVideo {
	openAIVideo := dto.NewOpenAIVideo()
	openAIVideo.ID = t.TaskID
	openAIVideo.Status = t.Status.ToVideoStatus()
	openAIVideo.Model = t.Properties.OriginModelName
	openAIVideo.SetProgressStr(t.Progress)
	openAIVideo.CreatedAt = t.CreatedAt
	if t.PrivateData.VideoStorage != nil {
		var result VideoStorageResult
		if common.Unmarshal(t.Data, &result) == nil && result.Duration > 0 {
			openAIVideo.Seconds = strconv.Itoa(result.Duration)
		}
	}
	if t.Status == TaskStatusSuccess || t.Status == TaskStatusFailure {
		openAIVideo.CompletedAt = t.FinishTime
		if openAIVideo.CompletedAt == 0 {
			openAIVideo.CompletedAt = t.UpdatedAt
		}
	}
	if t.Status == TaskStatusFailure {
		openAIVideo.Error = &dto.OpenAIVideoError{Message: t.FailReason, Code: "task_failed"}
	} else if url := t.GetResultURL(); url != "" {
		openAIVideo.SetMetadata("url", url)
	}
	return openAIVideo
}
