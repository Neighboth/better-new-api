// Aepi capacity queue admitter.
//
// Lives in the controller package because admission replays the full
// RelayTask pipeline (selection, billing, insertion, settlement) against a
// test context, and RelayTask is controller code.
package controller

import (
	"bytes"
	"fmt"
	"net/http"
	"net/http/httptest"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/logger"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/relay"
	taskcommon "github.com/QuantumNous/new-api/relay/channel/task/taskcommon"
)

// StartAepiTaskQueueDispatcher admits queued Aepi submissions FIFO as soon as
// a slot frees. Runs until process exit; the claim is a CAS on the row, so a
// crashed or concurrent admitter cannot double-submit a task.
func StartAepiTaskQueueDispatcher() {
	go func() {
		for {
			time.Sleep(2 * time.Second)
			AdmitQueuedAepiTaskOnce()
		}
	}()
}

var aepiAdmitLock = make(chan struct{}, 1)

const queuedAdmissionKey constant.ContextKey = "aepi_queued_admission"

// AdmitQueuedAepiTaskOnce claims the oldest queued Aepi task and submits it.
// The placeholder becomes the admitted job in place, is re-queued when the
// upstream keeps refusing with a retryable storm, or - when admission fails
// for good - marked as FAILURE so the user sees an end state instead of an error.
func AdmitQueuedAepiTaskOnce() bool {
	select {
	case aepiAdmitLock <- struct{}{}:
		defer func() { <-aepiAdmitLock }()
	default:
		return false
	}
	task := relay.FindClaimableQueuedAepiTask()
	if task == nil || relay.AepiInflightCount() >= relay.AepiConcurrentSlots {
		return false
	}
	if !claimQueuedAepiTask(task.ID) {
		return false
	}
	if len(task.PrivateData.EnqueuedRequest) == 0 {
		failQueuedAepiTask(task.ID, "queued task payload is missing")
		return true
	}
	defer func() {
		if r := recover(); r != nil {
			logger.LogError(nil, fmt.Sprintf("aepi admission panicked for task %d: %v", task.ID, r))
			failQueuedAepiTask(task.ID, fmt.Sprintf("admission panic: %v", r))
		}
	}()

	w := httptest.NewRecorder()
	testCtx, _ := gin.CreateTestContext(w)
	defer common.CleanupBodyStorage(testCtx)
	req, err := http.NewRequest(http.MethodPost, "/pg/videos/generations", bytes.NewReader(task.PrivateData.EnqueuedRequest))
	if err != nil {
		failQueuedAepiTask(task.ID, err.Error())
		return true
	}
	req.Header.Set("Content-Type", task.PrivateData.EnqueuedContentType)
	testCtx.Request = req
	testCtx.Set("id", task.UserId)
	testCtx.Set(string(constant.ContextKeyUserId), task.UserId)
	testCtx.Set(string(constant.ContextKeyUserQuota), 999999999) // the real gate is NewBillingSession → wallet; this feeds RelayInfo only
	testCtx.Set("token_name", fmt.Sprintf("playground-%s", task.Group))
	testCtx.Set("token_id", 0)
	testCtx.Set("token_key", "")
	testCtx.Set("token_unlimited", false)
	testCtx.Set(string(constant.ContextKeyTokenGroup), task.Group)
	testCtx.Set(string(constant.ContextKeyUserGroup), task.Group)
	testCtx.Set(string(constant.ContextKeyUsingGroup), task.Group)
	testCtx.Set(string(constant.ContextKeyUserEmail), "")
	testCtx.Set(string(constant.ContextKeyOriginalModel), task.Properties.OriginModelName)
	testCtx.Set("aepi_queued_task_force_public", task.TaskID)
	testCtx.Set(string(queuedAdmissionKey), task)
	if task.PrivateData.WindowGroup != "" {
		testCtx.Set(string(constant.ContextKeyUserGroup), task.PrivateData.WindowGroup)
	}

	RelayTask(testCtx)
	if w.Code == http.StatusTooManyRequests {
		failQueuedAepiTask(task.ID, "Provider rate limited admission (429); wait before submitting a new task.")
		return true
	}

	if w.Code >= http.StatusBadRequest {
		failQueuedAepiTask(task.ID, "admission failed: see the relay logs for detail")
	}
	return true
}

func claimQueuedAepiTask(id int64) bool {
	res := model.DB.Model(&model.Task{}).
		Where("id = ? AND status = ?", id, model.TaskStatusQueued).
		Updates(map[string]interface{}{
			"status":   model.TaskStatusInProgress,
			"progress": taskcommon.ProgressQueued,
		})
	return res.RowsAffected == 1
}

func failQueuedAepiTask(id int64, reason string) {
	var task model.Task
	if err := model.DB.Where("id = ? AND status = ?", id, model.TaskStatusInProgress).First(&task).Error; err == nil {
		relay.FailAepiAdmission(&task, reason, time.Now().Unix())
	}
}
