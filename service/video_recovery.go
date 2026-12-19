package service

import (
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/sha256"
	"errors"
	"fmt"
	"net/http"
	"os"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	"github.com/QuantumNous/new-api/setting/operation_setting"
)

const maxVideoStorageAttempts = 3

var videoJobFile = regexp.MustCompile(`^[0-9]+_[0-9]+_[a-zA-Z0-9]{16}\.(mp4|mov|mkv|webm)$`)

// A provider response may repeat a signed URL in arbitrary fields. Persist an
// allowlist instead, including the duration used by Aepi and Kling clients.
func videoStorageDuration(data []byte) int {
	var fields struct {
		Duration int `json:"duration"`
		Data     struct {
			TaskResult struct {
				Videos []struct {
					Duration string `json:"duration"`
				} `json:"videos"`
			} `json:"task_result"`
		} `json:"data"`
	}
	if common.Unmarshal(data, &fields) != nil {
		return 0
	}
	if fields.Duration == 0 && len(fields.Data.TaskResult.Videos) > 0 {
		fields.Duration, _ = strconv.Atoi(fields.Data.TaskResult.Videos[0].Duration)
	}
	if fields.Duration <= 0 || fields.Duration > relaycommon.MaxTaskDurationSeconds {
		return 0
	}
	return fields.Duration
}

// The download URL is a short-lived capability. Bind it to its owner and row;
// all workers must share a stable CRYPTO_SECRET across restarts.
func videoSourceCipher(task *model.Task) (cipher.AEAD, error) {
	key := sha256.Sum256([]byte(common.GenerateHMAC(fmt.Sprintf("video-storage:v1:%d:%d:%d", task.UserId, task.ChannelId, task.ID))))
	block, err := aes.NewCipher(key[:])
	if err != nil {
		return nil, err
	}
	return cipher.NewGCMWithRandomNonce(block)
}

// A new attempt can adopt a completed rename, never a partial file. Give a
// replacement download its own basename so a paused old worker cannot replace it.
func recoverVideoAsset(task *model.Task, job model.VideoStorageJob, asset *model.VideoAsset) error {
	if !videoJobFile.MatchString(job.FileName) || !strings.HasPrefix(job.FileName, strconv.Itoa(task.UserId)+"_") {
		return &VideoStorageError{Stage: "disk"}
	}
	previous := *asset
	previous.FileName = job.FileName
	path, _ := storedAssetLocation(task.UserId, previous)
	info, err := os.Lstat(path)
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil || !info.Mode().IsRegular() || info.Size() <= 0 {
		return &VideoStorageError{Stage: "disk", Cause: err}
	}
	if info.Size() > operation_setting.VideoAssetMaxBytes() {
		return &VideoStorageError{Stage: "size"}
	}
	asset.FileName, asset.Size = job.FileName, info.Size()
	return nil
}

// A nil result means a persisted storage job, not another generation poll.
func runVideoStorageJob(ctx context.Context, adaptor TaskPollingAdaptor, ch *model.Channel, task *model.Task, result *relaycommon.TaskInfo) error {
	started := time.Now()
	seal, err := videoSourceCipher(task)
	if err != nil {
		return err
	}
	var job model.VideoStorageJob
	var failure error
	var source string
	if result == nil {
		if task.PrivateData.VideoStorage == nil {
			return errors.New("missing video storage job")
		}
		job = *task.PrivateData.VideoStorage
		result = &relaycommon.TaskInfo{Status: model.TaskStatusSuccess, CompletionTokens: job.CompletionTokens, TotalTokens: job.TotalTokens}
		plain, openErr := seal.Open(nil, nil, job.Source, []byte(task.TaskID))
		if openErr != nil {
			failure = &VideoStorageError{Stage: "url"}
		}
		source = string(plain)
	} else {
		source = result.Url
		job.Source = seal.Seal(nil, nil, []byte(source), []byte(task.TaskID))
		job.CompletionTokens, job.TotalTokens = result.CompletionTokens, result.TotalTokens
	}
	duration := videoStorageDuration(task.Data)
	task.SetData(model.VideoStorageResult{ID: task.TaskID, Status: "processing", Progress: 99, Duration: duration})
	asset := newVideoAsset(task.UserId, task.TaskID, "video", source)
	previous := job.FileName
	if previous != "" {
		if err := recoverVideoAsset(task, job, asset); err != nil {
			failure = err
		} else if asset.Size > 0 {
			failure = nil // a committed rename no longer needs the source
		}
	}
	// A worker may die before writing the retry decision. Count claimed
	// attempts, but still allow a completed rename to be committed locally.
	if job.Attempts >= maxVideoStorageAttempts && asset.Size == 0 && failure == nil {
		failure = &VideoStorageError{Stage: "interrupted"}
	}
	var proxy string
	if ch == nil {
		failure = &VideoStorageError{Stage: "proxy"}
	} else {
		proxy = ch.GetSetting().Proxy
	}
	if asset.Size == 0 && failure == nil {
		if proxy == "" && IsUnifiedTunnelEnabledForChannel(ch.Id) {
			sel, ok := AcquireUnifiedAnonTunnel(ch.Id, nil)
			if !ok || sel == nil || sel.ProxyURL == "" {
				failure = &VideoStorageError{Stage: "proxy"}
			} else {
				proxy = sel.ProxyURL
				defer sel.Release()
			}
		}
		route := common.GenerateHMAC("video-storage-route:" + proxy)
		if job.RouteHash != "" && job.RouteHash != route {
			failure = &VideoStorageError{Stage: "proxy"}
		} else if failure == nil {
			job.RouteHash = route
		}
	}
	job.FileName = asset.FileName
	if job.Attempts < maxVideoStorageAttempts {
		job.Attempts++
	}
	lease := time.Now().Add(4 * time.Minute).Unix()
	won, err := task.ClaimVideoStorage(job, lease)
	if err != nil || !won {
		return err
	}
	if previous != "" && previous != job.FileName && videoJobFile.MatchString(previous) && strings.HasPrefix(previous, strconv.Itoa(task.UserId)+"_") {
		path, _ := storedAssetLocation(task.UserId, model.VideoAsset{FileName: previous})
		_ = os.Remove(path + ".part")
		_ = os.Remove(path + ".part.wm.mp4")
	}
	if asset.Size == 0 && failure == nil {
		name := strings.TrimSpace(task.Properties.OriginModelName)
		if name == "" {
			name = strings.TrimSpace(task.Properties.UpstreamModelName)
		}
		storeCtx, cancel := context.WithTimeout(ctx, 3*time.Minute)
		failure = downloadVideoAsset(storeCtx, asset, source, name, proxy, ch.Id)
		cancel()
	}
	path, public := storedAssetLocation(task.UserId, *asset)
	legacyHold := ""
	if failure == nil {
		legacyHold, err = beginLegacyTaskWalletHold(task)
		if err != nil {
			return errors.New("video storage wallet guard unavailable")
		}
		complete := *task
		complete.PrivateData.ResultURL = public
		complete.Status, complete.Progress, complete.FinishTime = model.TaskStatusSuccess, "100%", time.Now().Unix()
		complete.WindowUsage = videoWindowUsage(ch.Type, result)
		complete.SetData(model.VideoStorageResult{ID: task.TaskID, Status: "done", Progress: 100, Duration: duration, Output: map[string]string{"url": public}})
		won, err = complete.FinishVideoStorage(lease, asset, VideoMaxQuotaBytes())
		if err == nil {
			if !won {
				releaseLegacyTaskWalletHold(ctx, task, legacyHold)
				return nil
			}
			*task = complete
			if settleTaskBillingOnComplete(ctx, adaptor, task, result) {
				releaseTaskWalletHold(ctx, task)
				releaseLegacyTaskWalletHold(ctx, task, legacyHold)
			}
			return nil
		}
		failure = &VideoStorageError{Stage: "database", Cause: err}
	}
	var issue *VideoStorageError
	if errors.Is(failure, ErrVideoStorageQuotaExceeded) {
		issue = &VideoStorageError{Stage: "quota"}
	} else if !errors.As(failure, &issue) {
		return errors.New("unclassified video storage failure")
	}
	job.LastStage, job.LastHTTP = issue.Stage, issue.StatusCode
	task.PrivateData.VideoStorage = &job
	now := time.Now().Unix()
	retry := issue.Stage == "disk" || issue.Stage == "database" || issue.Stage == "proxy" ||
		issue.Stage == "download" && (issue.StatusCode == 0 || issue.StatusCode == http.StatusRequestTimeout || issue.StatusCode == http.StatusTooManyRequests || issue.StatusCode >= 500)
	if retry && job.Attempts < maxVideoStorageAttempts {
		task.VideoStorageDue = max(now+int64(15*job.Attempts), issue.RetryAt)
		if task.VideoStorageDue == lease {
			task.VideoStorageDue++
		}
	} else {
		if legacyHold == "" {
			legacyHold, err = beginLegacyTaskWalletHold(task)
			if err != nil {
				return errors.New("video storage wallet guard unavailable")
			}
		}
		task.Status, task.Progress, task.FinishTime = model.TaskStatusFailure, "100%", now
		task.FailReason = issue.Error()
		task.SetData(model.VideoStorageResult{ID: task.TaskID, Status: "error", Progress: 100, Duration: duration, Error: task.FailReason})
		markHeldTaskRefundPending(task)
	}
	common.SysError(fmt.Sprintf("video storage task_row=%d attempt=%d stage=%s upstream_status=%d bytes=%d elapsed_ms=%d status=%s cause_class=%s", task.ID, job.Attempts, job.LastStage, job.LastHTTP, asset.Size, time.Since(started).Milliseconds(), task.Status, videoStorageCauseClass(issue.Stage, issue.Cause)))
	won, err = task.FinishVideoStorage(lease, nil, 0)
	if err != nil {
		return errors.New("could not persist video storage failure")
	}
	if !won || task.Status == model.TaskStatusInProgress {
		releaseLegacyTaskWalletHold(ctx, task, legacyHold)
		return nil
	}
	// A lost or ambiguous commit may have published this file. Only a winning
	// failure transition proves that no successful worker owns it.
	if asset.Size > 0 {
		_ = os.Remove(path)
	}
	if task.Quota == 0 || RefundTaskQuota(ctx, task, task.FailReason) {
		releaseTaskWalletHold(ctx, task)
		releaseLegacyTaskWalletHold(ctx, task, legacyHold)
	}
	return nil
}
