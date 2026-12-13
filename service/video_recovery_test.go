package service

import (
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/setting/system_setting"
	"github.com/glebarez/sqlite"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

func TestVideoStorageFreshProcessResumesAfterInterruptedDownload(t *testing.T) {
	if os.Getenv("VIDEO_TEST_CHILD") == "" {
		dir := t.TempDir()
		for _, phase := range []string{"download", "recover"} {
			cmd := exec.CommandContext(t.Context(), os.Args[0], "-test.run=^TestVideoStorageFreshProcessResumesAfterInterruptedDownload$")
			cmd.Dir = dir
			cmd.Env = append(os.Environ(), "VIDEO_TEST_CHILD="+phase)
			output, err := cmd.CombinedOutput()
			if phase == "download" {
				require.Equal(t, 27, cmd.ProcessState.ExitCode(), "%s", output)
			} else {
				require.NoError(t, err, "%s", output)
			}
		}
		return
	}
	// Child processes share only a file database, storage and the deployment key.
	common.CryptoSecret = "storage-restart-test"
	system_setting.GetFetchSetting().EnableSSRFProtection = false
	db, err := gorm.Open(sqlite.Open("resume.sqlite"), &gorm.Config{})
	require.NoError(t, err)
	model.DB, model.LOG_DB = db, db
	require.NoError(t, db.AutoMigrate(&model.User{}, &model.Task{}, &model.Channel{}, &model.VideoAsset{}, &model.WalletTransferHold{}, &model.WalletHoldEvent{}, &model.ProxyPoolChannelPsiphon{}))
	const url = "https://media.example/output.mp4?signature=fixture"
	if os.Getenv("VIDEO_TEST_CHILD") == "download" {
		seedUserWithRole(t, 50, common.RoleCommonUser)
		seedTaskPollingChannel(t, 515, true)
		var ch model.Channel
		require.NoError(t, db.First(&ch, 515).Error)
		task := &model.Task{UserId: 50, ChannelId: 515, TaskID: "public-restart", Platform: "kling", Status: model.TaskStatusInProgress, Progress: "50%"}
		require.NoError(t, db.Create(task).Error)
		httpClient = &http.Client{Transport: webpageRenderTransport(func(req *http.Request) (*http.Response, error) {
			return &http.Response{StatusCode: 200, Body: io.NopCloser(interruptedVideoBody{})}, nil
		})}
		require.NoError(t, updateVideoSingleTask(t.Context(), &successfulVideoPollingAdaptor{resultURL: url}, &ch, "1", map[string]*model.Task{"1": task}))
		t.Fatal("download did not interrupt the worker")
	}
	var pending model.Task
	require.NoError(t, db.First(&pending).Error)
	require.NotNil(t, pending.PrivateData.VideoStorage)
	partial := filepath.Join("uploads/videos/50", pending.PrivateData.VideoStorage.FileName+".part")
	require.FileExists(t, partial)
	require.Empty(t, pending.GetResultURL())
	require.NoError(t, db.Model(&pending).Update("video_storage_due", time.Now().Unix()-1).Error)
	httpClient = &http.Client{Transport: webpageRenderTransport(func(req *http.Request) (*http.Response, error) {
		assert.Equal(t, url, req.URL.String())
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader("complete"))}, nil
	})}
	adaptor := &taskPollingFetchAdaptor{}
	GetTaskAdaptorFunc = func(constant.TaskPlatform) TaskPollingAdaptor { return adaptor }
	constant.TaskQueryLimit = 1
	RunTaskPollingOnce(t.Context(), nil)
	var stored model.Task
	require.NoError(t, db.First(&stored).Error)
	require.EqualValues(t, model.TaskStatusSuccess, stored.Status)
	assert.Zero(t, adaptor.fetchCount())
	assert.NoFileExists(t, partial)
	data, err := os.ReadFile(strings.TrimPrefix(stored.GetResultURL(), "/"))
	require.NoError(t, err)
	assert.Equal(t, "complete", string(data))
}

type interruptedVideoBody struct{}

func (interruptedVideoBody) Read([]byte) (int, error) {
	os.Exit(27) // .part is open and no deferred cleanup runs
	return 0, io.EOF
}

func videoRecoveryFixture(t *testing.T) (*model.Task, *model.Channel) {
	t.Helper()
	configureVideoDownloadTest(t)
	require.NoError(t, model.DB.AutoMigrate(&model.ProxyPoolChannelPsiphon{}))
	seedTaskPollingChannel(t, 515, true)
	var channel model.Channel
	require.NoError(t, model.DB.First(&channel, 515).Error)
	task := &model.Task{UserId: 50, ChannelId: 515, TaskID: "public-video", Platform: "kling", Status: model.TaskStatusInProgress, SubmitTime: time.Now().Unix(), Progress: "50%", PrivateData: model.TaskPrivateData{UpstreamTaskID: strings.Repeat("x", 90)}}
	require.NoError(t, model.DB.Create(task).Error)
	return task, &channel
}

func TestVideoStorageStalePollCannotSaveTwice(t *testing.T) {
	task, ch := videoRecoveryFixture(t)
	stale := *task
	adaptor := &successfulVideoPollingAdaptor{resultURL: "https://media.example/result.mp4?signature=private"}
	gets := 0
	httpClient = &http.Client{Transport: webpageRenderTransport(func(req *http.Request) (*http.Response, error) {
		gets++
		return &http.Response{StatusCode: http.StatusOK, ContentLength: 5, Body: io.NopCloser(strings.NewReader("video"))}, nil
	})}
	for _, item := range []*model.Task{task, &stale} {
		require.NoError(t, updateVideoSingleTask(t.Context(), adaptor, ch, "job", map[string]*model.Task{"job": item}))
	}
	var stored model.Task
	require.NoError(t, model.DB.First(&stored, task.ID).Error)
	require.EqualValues(t, model.TaskStatusSuccess, stored.Status)
	assert.NotContains(t, string(stored.Data), "signature")
	assert.Equal(t, 1, gets)
	assert.Equal(t, 1, adaptor.settleCalls)
	var assets []model.VideoAsset
	require.NoError(t, model.DB.Find(&assets).Error)
	require.Len(t, assets, 1)
	assert.Equal(t, task.TaskID, assets[0].TaskId)
	f, err := OpenTaskVideo(&stored)
	require.NoError(t, err)
	require.NoError(t, f.Close())
}

func TestVideoStorageExpiredWorkerCannotPublishOrExceedAttemptBudget(t *testing.T) {
	task, ch := videoRecoveryFixture(t)
	adaptor := &successfulVideoPollingAdaptor{resultURL: "https://media.example/video.mp4"}
	gets := 0
	httpClient = &http.Client{Transport: webpageRenderTransport(func(req *http.Request) (*http.Response, error) {
		gets++
		return &http.Response{StatusCode: 503, Body: http.NoBody}, nil
	})}
	require.NoError(t, updateVideoSingleTask(t.Context(), adaptor, ch, "job", map[string]*model.Task{"job": task}))
	require.NotNil(t, task.PrivateData.VideoStorage)
	// Simulate two workers crashing before they could record their failures.
	for attempt := 2; attempt <= 3; attempt++ {
		task.VideoStorageDue = time.Now().Unix() - 1
		require.NoError(t, model.DB.Model(task).Update("video_storage_due", task.VideoStorageDue).Error)
		job := *task.PrivateData.VideoStorage
		job.Attempts = attempt
		won, err := task.ClaimVideoStorage(job, time.Now().Unix()+240)
		require.NoError(t, err)
		require.True(t, won)
	}
	stale := *task
	lease := stale.VideoStorageDue
	task.VideoStorageDue = time.Now().Unix() - 1
	require.NoError(t, model.DB.Model(task).Update("video_storage_due", task.VideoStorageDue).Error)
	require.NoError(t, updateVideoSingleTask(t.Context(), adaptor, ch, "job", map[string]*model.Task{"job": task}))
	stale.Status = model.TaskStatusFailure
	won, err := stale.FinishVideoStorage(lease, nil, 0)
	require.NoError(t, err)
	assert.False(t, won)
	var stored model.Task
	require.NoError(t, model.DB.First(&stored, task.ID).Error)
	assert.EqualValues(t, model.TaskStatusFailure, stored.Status)
	assert.Equal(t, 3, stored.PrivateData.VideoStorage.Attempts)
	assert.Equal(t, 1, gets)
}

func TestVideoStorageRecoveryAfterTemporaryFailure(t *testing.T) {
	task, ch := videoRecoveryFixture(t)
	adaptor := &successfulVideoPollingAdaptor{resultURL: "https://media.example/result.mp4?signature=private"}
	gets := 0
	httpClient = &http.Client{Transport: webpageRenderTransport(func(req *http.Request) (*http.Response, error) {
		gets++
		assert.Equal(t, adaptor.resultURL, req.URL.String())
		var pending model.Task
		if assert.NoError(t, model.DB.First(&pending, task.ID).Error) {
			assert.Equal(t, "99%", pending.Progress, "claim must be durable before GET")
			assert.Empty(t, pending.GetResultURL())
			assert.Empty(t, model.GetAllUnFinishSyncTasks(10), "active worker owns the lease")
		}
		if gets == 1 {
			return &http.Response{StatusCode: 503, Body: http.NoBody}, nil
		}
		return &http.Response{StatusCode: 200, ContentLength: 5, Body: io.NopCloser(strings.NewReader("video"))}, nil
	})}
	require.NoError(t, updateVideoSingleTask(t.Context(), adaptor, ch, "job", map[string]*model.Task{"job": task}))
	var pending model.Task
	require.NoError(t, model.DB.First(&pending, task.ID).Error)
	require.EqualValues(t, model.TaskStatusInProgress, pending.Status)
	assert.Zero(t, adaptor.settleCalls)
	response, err := common.Marshal(pending)
	require.NoError(t, err)
	assert.NotContains(t, string(response), "signature")
	privatePending, err := common.Marshal(pending.PrivateData)
	require.NoError(t, err)
	assert.NotContains(t, string(privatePending), "signature")
	require.NotNil(t, pending.PrivateData.VideoStorage)
	assert.Equal(t, 503, pending.PrivateData.VideoStorage.LastHTTP)
	assert.False(t, model.HasUnfinishedSyncTasks(), "wait for retry deadline without consuming the queue")
	require.NoError(t, model.DB.Model(&model.Task{}).Where("id = ?", task.ID).Updates(map[string]any{"video_storage_due": time.Now().Unix() - 1, "submit_time": 1}).Error)
	freshAdaptor := &taskPollingFetchAdaptor{}
	oldFactory, oldLimit, oldTimeout := GetTaskAdaptorFunc, constant.TaskQueryLimit, constant.TaskTimeoutMinutes
	GetTaskAdaptorFunc = func(constant.TaskPlatform) TaskPollingAdaptor { return freshAdaptor }
	constant.TaskQueryLimit, constant.TaskTimeoutMinutes = 10, 1
	t.Cleanup(func() {
		GetTaskAdaptorFunc, constant.TaskQueryLimit, constant.TaskTimeoutMinutes = oldFactory, oldLimit, oldTimeout
	})
	RunTaskPollingOnce(t.Context(), nil)
	var stored model.Task
	require.NoError(t, model.DB.First(&stored, task.ID).Error)
	require.EqualValues(t, model.TaskStatusSuccess, stored.Status)
	assert.Equal(t, 2, gets)
	assert.Zero(t, freshAdaptor.fetchCount())
	assert.True(t, strings.HasPrefix(stored.GetResultURL(), "/uploads/videos/50/"))
	private, err := common.Marshal(stored.PrivateData)
	require.NoError(t, err)
	assert.NotContains(t, string(private), "signature")
	assert.Equal(t, 2, stored.PrivateData.VideoStorage.Attempts)
	assert.Equal(t, "download", stored.PrivateData.VideoStorage.LastStage)
}

func TestVideoStorageMissingChannelDoesNotStrandDueJobs(t *testing.T) {
	task, ch := videoRecoveryFixture(t)
	adaptor := &successfulVideoPollingAdaptor{resultURL: "https://media.example/result.mp4"}
	gets := 0
	httpClient = &http.Client{Transport: webpageRenderTransport(func(*http.Request) (*http.Response, error) {
		gets++
		return &http.Response{StatusCode: 503, Body: http.NoBody}, nil
	})}
	require.NoError(t, updateVideoSingleTask(t.Context(), adaptor, ch, "row", map[string]*model.Task{"row": task}))
	require.NoError(t, model.DB.Delete(ch).Error)
	oldFactory, oldLimit := GetTaskAdaptorFunc, constant.TaskQueryLimit
	GetTaskAdaptorFunc = func(constant.TaskPlatform) TaskPollingAdaptor { return adaptor }
	constant.TaskQueryLimit = 1
	t.Cleanup(func() { GetTaskAdaptorFunc, constant.TaskQueryLimit = oldFactory, oldLimit })
	for _, expected := range []string{model.TaskStatusInProgress, model.TaskStatusFailure} {
		require.NoError(t, model.DB.Model(task).Update("video_storage_due", time.Now().Unix()-1).Error)
		RunTaskPollingOnce(t.Context(), nil)
		var stored model.Task
		require.NoError(t, model.DB.First(&stored, task.ID).Error)
		assert.EqualValues(t, expected, stored.Status)
		assert.False(t, model.HasUnfinishedSyncTasks(), "the row must not permanently occupy the polling queue")
		assert.Empty(t, stored.GetResultURL())
	}
	assert.Equal(t, 1, gets, "no direct download without channel configuration")
}

func TestVideoStorageRecoversRenamedFileAfterDatabaseRollback(t *testing.T) {
	task, ch := videoRecoveryFixture(t)
	adaptor := &successfulVideoPollingAdaptor{resultURL: "https://media.example/result.mp4?signature=private"}
	gets := 0
	httpClient = &http.Client{Transport: webpageRenderTransport(func(req *http.Request) (*http.Response, error) {
		gets++
		return &http.Response{StatusCode: 200, ContentLength: 5, Body: io.NopCloser(strings.NewReader("video"))}, nil
	})}
	// SQLite fixture: force the insert to fail after the terminal task UPDATE.
	require.NoError(t, model.DB.Exec(`CREATE TRIGGER reject_asset BEFORE INSERT ON video_assets BEGIN SELECT RAISE(ABORT, 'fixture database details'); END`).Error)
	t.Cleanup(func() { require.NoError(t, model.DB.Exec(`DROP TRIGGER IF EXISTS reject_asset`).Error) })
	require.NoError(t, updateVideoSingleTask(t.Context(), adaptor, ch, "row", map[string]*model.Task{"row": task}))
	var pending model.Task
	require.NoError(t, model.DB.First(&pending, task.ID).Error)
	require.EqualValues(t, model.TaskStatusInProgress, pending.Status)
	assert.Empty(t, pending.GetResultURL())
	assert.Empty(t, pending.FailReason)
	require.NotNil(t, pending.PrivateData.VideoStorage)
	assert.Equal(t, "database", pending.PrivateData.VideoStorage.LastStage)
	assert.Zero(t, adaptor.settleCalls)
	used, err := model.ActiveVideoStorageBytes(50)
	require.NoError(t, err)
	assert.Zero(t, used)
	require.NoError(t, model.DB.Exec(`DROP TRIGGER reject_asset`).Error)
	require.NoError(t, model.DB.Model(&pending).Update("video_storage_due", time.Now().Unix()-1).Error)
	rows := model.GetAllUnFinishSyncTasks(1)
	require.Len(t, rows, 1)
	require.NoError(t, updateVideoSingleTask(t.Context(), adaptor, ch, "row", map[string]*model.Task{"row": rows[0]}))
	var stored model.Task
	require.NoError(t, model.DB.First(&stored, task.ID).Error)
	require.EqualValues(t, model.TaskStatusSuccess, stored.Status)
	assert.Equal(t, 1, gets)
	assert.Equal(t, 1, adaptor.settleCalls)
	data, err := os.ReadFile(strings.TrimPrefix(stored.GetResultURL(), "/"))
	require.NoError(t, err)
	assert.Equal(t, "video", string(data))
	used, err = model.ActiveVideoStorageBytes(50)
	require.NoError(t, err)
	assert.EqualValues(t, 5, used)
	var open int64
	require.NoError(t, model.DB.Model(&model.WalletTransferHold{}).Where("user_id = ? AND state = ?", 50, "open").Count(&open).Error)
	assert.Zero(t, open)
}

func TestVideoStorageRetryAfterSurvivesCooldownCacheLoss(t *testing.T) {
	task, ch := videoRecoveryFixture(t)
	adaptor := &successfulVideoPollingAdaptor{resultURL: "https://media.example/result.mp4?signature=private"}
	gets := 0
	httpClient = &http.Client{Transport: webpageRenderTransport(func(req *http.Request) (*http.Response, error) {
		gets++
		return &http.Response{StatusCode: 429, Header: http.Header{"Retry-After": {"90001"}}, Body: http.NoBody}, nil
	})}
	before := time.Now().Unix()
	require.NoError(t, updateVideoSingleTask(t.Context(), adaptor, ch, "row", map[string]*model.Task{"row": task}))
	providerLimits = &webRequestLimits{hosts: make(map[string]*webHostState)}
	var pending model.Task
	require.NoError(t, model.DB.First(&pending, task.ID).Error)
	require.EqualValues(t, model.TaskStatusInProgress, pending.Status)
	assert.GreaterOrEqual(t, pending.VideoStorageDue, before+90001)
	assert.False(t, model.HasUnfinishedSyncTasks())
	require.NoError(t, updateVideoSingleTask(t.Context(), adaptor, ch, "row", map[string]*model.Task{"row": &pending}))
	assert.Equal(t, 1, gets)
	assert.Zero(t, adaptor.settleCalls)
}

func TestVideoStorageQuotaAtCommitFailsWithoutPublishing(t *testing.T) {
	task, ch := videoRecoveryFixture(t)
	adaptor := &successfulVideoPollingAdaptor{resultURL: "https://media.example/result.mp4?signature=private"}
	httpClient = &http.Client{Transport: webpageRenderTransport(func(req *http.Request) (*http.Response, error) {
		seedBigVideoAsset(t, 50, "other", "other.mp4", VideoMaxQuotaBytes()-4)
		return &http.Response{StatusCode: 200, ContentLength: -1, Body: io.NopCloser(strings.NewReader("video"))}, nil
	})}
	require.NoError(t, updateVideoSingleTask(t.Context(), adaptor, ch, "row", map[string]*model.Task{"row": task}))
	var stored model.Task
	require.NoError(t, model.DB.First(&stored, task.ID).Error)
	require.EqualValues(t, model.TaskStatusFailure, stored.Status)
	assert.Contains(t, stored.FailReason, "quota")
	assert.Empty(t, stored.GetResultURL())
	assert.Zero(t, stored.VideoStorageDue)
	assert.Zero(t, adaptor.settleCalls)
	require.NotNil(t, stored.PrivateData.VideoStorage)
	assert.Equal(t, "quota", stored.PrivateData.VideoStorage.LastStage)
	files, err := filepath.Glob("uploads/videos/50/*")
	require.NoError(t, err)
	assert.Empty(t, files)
}

func TestVideoStorageDiskFailureExhaustsRetriesAndRefundsOnce(t *testing.T) {
	task, ch := videoRecoveryFixture(t)
	hold, err := model.BeginWalletTransferHold(task.UserId)
	require.NoError(t, err)
	task.Quota = 20
	task.PrivateData.BillingSource, task.PrivateData.WalletHoldID = BillingSourceWallet, hold
	require.NoError(t, task.Update())
	adaptor := &successfulVideoPollingAdaptor{resultURL: "https://media.example/result.mp4?signature=private"}
	require.NoError(t, os.WriteFile("uploads", []byte("fixture"), 0600))
	httpClient = &http.Client{Transport: webpageRenderTransport(func(req *http.Request) (*http.Response, error) {
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader("video"))}, nil
	})}
	for attempt := 1; attempt <= 3; attempt++ {
		stale := *task
		require.NoError(t, updateVideoSingleTask(t.Context(), adaptor, ch, "job", map[string]*model.Task{"job": task}))
		var current model.Task
		require.NoError(t, model.DB.First(&current, task.ID).Error)
		require.NotNil(t, current.PrivateData.VideoStorage)
		assert.Equal(t, "disk", current.PrivateData.VideoStorage.LastStage)
		assert.Equal(t, attempt, current.PrivateData.VideoStorage.Attempts)
		assert.Empty(t, current.GetResultURL())
		if attempt < 3 {
			require.EqualValues(t, model.TaskStatusInProgress, current.Status)
			assert.False(t, current.RefundPending)
			current.VideoStorageDue = time.Now().Unix() - 1
			require.NoError(t, model.DB.Model(&current).Update("video_storage_due", current.VideoStorageDue).Error)
			task = &current
			continue
		}
		require.EqualValues(t, model.TaskStatusFailure, current.Status)
		assert.Contains(t, current.FailReason, "disk space")
		assert.Empty(t, current.PrivateData.VideoStorage.Source)
		require.NoError(t, updateVideoSingleTask(t.Context(), adaptor, ch, "job", map[string]*model.Task{"job": &stale}))
	}
	var user model.User
	require.NoError(t, model.DB.First(&user, task.UserId).Error)
	assert.Equal(t, 1020, user.Quota)
	assert.Zero(t, adaptor.settleCalls)
}
