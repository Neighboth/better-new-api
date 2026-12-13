package service

import (
	"bytes"
	"context"
	"io"
	"net/http"
	"sync"
	"testing"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	taskdto "github.com/QuantumNous/new-api/dto"
	"github.com/QuantumNous/new-api/model"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	"github.com/QuantumNous/new-api/relaykit/dto"
	"github.com/QuantumNous/new-api/setting"
	"github.com/bytedance/gopkg/util/gopool"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type taskPollingFetchAdaptor struct {
	mu           sync.Mutex
	taskIDs      []string
	fetched      chan string
	blockTaskID  string
	blockStarted chan struct{}
	releaseBlock chan struct{}
	blockOnce    sync.Once
}

type sunoFailurePollingAdaptor struct {
	failReason string
}

type successfulVideoPollingAdaptor struct {
	resultURL   string
	settleCalls int
}

type windowVideoAdaptor struct {
	successfulVideoPollingAdaptor
	usage relaycommon.TaskInfo
}

func (*windowVideoAdaptor) FetchTask(_ string, _ string, _ map[string]any, _ string) (*http.Response, error) {
	return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(bytes.NewBufferString(`{"status":"succeeded","usage":{"completion_tokens":4,"total_tokens":7}}`))}, nil
}

func (a *windowVideoAdaptor) ParseTaskResult([]byte) (*relaycommon.TaskInfo, error) {
	result := a.usage
	result.Status = model.TaskStatusSuccess
	return &result, nil
}

func TestModelWindowVideoPollSettlesOnceAfterReload(t *testing.T) {
	truncate(t)
	require.NoError(t, model.DB.AutoMigrate(&model.ModelWindow{}))
	seedUser(t, 1, 1000)
	seedTaskPollingChannel(t, 501, true)
	var ch model.Channel
	require.NoError(t, model.DB.First(&ch, 501).Error)
	rules, err := setting.ParseModelWindows(`[{"group":"default","models":["v"],"seconds":60,"input":11,"output":20,"total":25}]`)
	require.NoError(t, err)
	for _, tc := range []struct {
		name                           string
		channelType, completion, total int
		want                           model.WindowUsage
	}{
		{"both", constant.ChannelTypeDoubaoVideo, 4, 7, model.WindowUsage{Input: 3, Output: 4, Total: 7}},
		{"total only", constant.ChannelTypeDoubaoVideo, 0, 7, model.WindowUsage{Input: 11, Output: 20, Total: 7}},
		{"output only", constant.ChannelTypeDoubaoVideo, 4, 0, model.WindowUsage{Input: 11, Output: 4, Total: 25}},
		{"money", constant.ChannelTypeKling, 4, 4, model.WindowUsage{Input: 11, Output: 20, Total: 25}},
		{"missing", constant.ChannelTypeAepi, 0, 0, model.WindowUsage{Input: 11, Output: 20, Total: 25}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ch.Type = tc.channelType
			adaptor := &windowVideoAdaptor{usage: relaycommon.TaskInfo{CompletionTokens: tc.completion, TotalTokens: tc.total}}
			t.Cleanup(func() {
				require.NoError(t, model.DB.Where("rule_id = ?", rules[0].ID).Delete(&model.ModelWindow{}).Error)
			})
			hold, err := model.ReserveTaskWindows(nil, 1, rules, 61)
			require.NoError(t, err)
			task := seedPollingTask(t, 501, "task_window", "remote_window")
			task.PrivateData.ModelWindows = hold.Snapshot()
			task.PrivateData.BillingContext = &model.TaskBillingContext{PerCallBilling: true}
			require.NoError(t, task.UpdatePrivateData())
			var fresh model.Task
			require.NoError(t, model.DB.First(&fresh, task.ID).Error)
			stale := fresh
			for _, copy := range []*model.Task{&fresh, &stale} {
				require.NoError(t, updateVideoSingleTask(context.Background(), adaptor, &ch, "remote_window", map[string]*model.Task{"remote_window": copy}))
			}
			var row model.ModelWindow
			require.NoError(t, model.DB.Where("rule_id = ?", rules[0].ID).First(&row).Error)
			assert.EqualValues(t, 1, row.Requests)
			assert.Equal(t, tc.want, row.WindowUsage)
		})
	}
}

func (a *successfulVideoPollingAdaptor) Init(_ *relaycommon.RelayInfo) {}

func (a *successfulVideoPollingAdaptor) FetchTask(_ string, _ string, body map[string]any, _ string) (*http.Response, error) {
	taskID, _ := body["task_id"].(string)
	responseBody, err := common.Marshal(taskdto.TaskResponse[model.Task]{
		Code: taskdto.TaskSuccessCode,
		Data: model.Task{
			TaskID:     taskID,
			Status:     model.TaskStatusSuccess,
			FailReason: a.resultURL,
		},
	})
	if err != nil {
		return nil, err
	}
	return &http.Response{
		StatusCode: http.StatusOK,
		Body:       io.NopCloser(bytes.NewReader(responseBody)),
	}, nil
}

func (a *successfulVideoPollingAdaptor) ParseTaskResult([]byte) (*relaycommon.TaskInfo, error) {
	return nil, nil
}

func (a *successfulVideoPollingAdaptor) AdjustBillingOnComplete(_ *model.Task, _ *relaycommon.TaskInfo) int {
	a.settleCalls++
	return 0
}

func (a *sunoFailurePollingAdaptor) Init(_ *relaycommon.RelayInfo) {}

func (a *sunoFailurePollingAdaptor) FetchTask(_ string, _ string, body map[string]any, _ string) (*http.Response, error) {
	taskIDs, _ := body["ids"].([]string)
	items := make([]taskdto.SunoDataResponse, 0, len(taskIDs))
	for _, taskID := range taskIDs {
		items = append(items, taskdto.SunoDataResponse{
			TaskID:     taskID,
			Status:     string(model.TaskStatusFailure),
			FailReason: a.failReason,
			FinishTime: time.Now().Unix(),
		})
	}

	responseBody, err := common.Marshal(taskdto.TaskResponse[[]taskdto.SunoDataResponse]{
		Code: taskdto.TaskSuccessCode,
		Data: items,
	})
	if err != nil {
		return nil, err
	}
	return &http.Response{
		StatusCode: http.StatusOK,
		Body:       io.NopCloser(bytes.NewReader(responseBody)),
	}, nil
}

func (a *sunoFailurePollingAdaptor) ParseTaskResult([]byte) (*relaycommon.TaskInfo, error) {
	return nil, nil
}

func (a *sunoFailurePollingAdaptor) AdjustBillingOnComplete(_ *model.Task, _ *relaycommon.TaskInfo) int {
	return 0
}

func (a *taskPollingFetchAdaptor) Init(_ *relaycommon.RelayInfo) {}

func (a *taskPollingFetchAdaptor) FetchTask(_ string, _ string, body map[string]any, _ string) (*http.Response, error) {
	taskID, _ := body["task_id"].(string)
	if taskID == a.blockTaskID && a.releaseBlock != nil {
		a.blockOnce.Do(func() {
			if a.blockStarted != nil {
				close(a.blockStarted)
			}
		})
		<-a.releaseBlock
	}

	a.mu.Lock()
	a.taskIDs = append(a.taskIDs, taskID)
	a.mu.Unlock()
	if a.fetched != nil {
		select {
		case a.fetched <- taskID:
		default:
		}
	}

	response := taskdto.TaskResponse[model.Task]{
		Code: taskdto.TaskSuccessCode,
		Data: model.Task{
			TaskID:   taskID,
			Status:   model.TaskStatusInProgress,
			Progress: "30%",
		},
	}
	responseBody, err := common.Marshal(response)
	if err != nil {
		return nil, err
	}
	return &http.Response{
		StatusCode: http.StatusOK,
		Body:       io.NopCloser(bytes.NewReader(responseBody)),
	}, nil
}

func (a *taskPollingFetchAdaptor) ParseTaskResult([]byte) (*relaycommon.TaskInfo, error) {
	return &relaycommon.TaskInfo{Status: model.TaskStatusInProgress}, nil
}

func (a *taskPollingFetchAdaptor) AdjustBillingOnComplete(_ *model.Task, _ *relaycommon.TaskInfo) int {
	return 0
}

func (a *taskPollingFetchAdaptor) fetchCount() int {
	a.mu.Lock()
	defer a.mu.Unlock()
	return len(a.taskIDs)
}

func (a *taskPollingFetchAdaptor) fetchedTaskIDs() []string {
	a.mu.Lock()
	defer a.mu.Unlock()
	return append([]string(nil), a.taskIDs...)
}

func seedTaskPollingChannel(t *testing.T, id int, disableSleep bool) {
	t.Helper()
	ch := &model.Channel{
		Id:     id,
		Type:   constant.ChannelTypeKling,
		Name:   "polling_channel",
		Key:    "sk-test",
		Status: common.ChannelStatusEnabled,
	}
	if disableSleep {
		ch.SetOtherSettings(dto.ChannelOtherSettings{DisableTaskPollingSleep: true})
	}
	require.NoError(t, model.DB.Create(ch).Error)
}

func seedPollingTask(t *testing.T, channelID int, publicID string, upstreamID string) *model.Task {
	t.Helper()
	task := &model.Task{
		TaskID:    publicID,
		Platform:  constant.TaskPlatform("kling"),
		UserId:    1,
		ChannelId: channelID,
		Action:    constant.TaskActionGenerate,
		Status:    model.TaskStatusInProgress,
		Progress:  "30%",
		CreatedAt: time.Now().Unix(),
		UpdatedAt: time.Now().Unix(),
		PrivateData: model.TaskPrivateData{
			UpstreamTaskID: upstreamID,
		},
	}
	require.NoError(t, model.DB.Create(task).Error)
	return task
}

func TestUpdateVideoTasksDefaultSleepWaitsBetweenTasks(t *testing.T) {
	truncate(t)

	const channelID = 101
	seedTaskPollingChannel(t, channelID, false)
	first := seedPollingTask(t, channelID, "task_public_1", "upstream_1")
	second := seedPollingTask(t, channelID, "task_public_2", "upstream_2")

	adaptor := &taskPollingFetchAdaptor{}
	previousFactory := GetTaskAdaptorFunc
	GetTaskAdaptorFunc = func(constant.TaskPlatform) TaskPollingAdaptor { return adaptor }
	t.Cleanup(func() { GetTaskAdaptorFunc = previousFactory })

	ctx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
	defer cancel()

	err := UpdateVideoTasks(ctx, constant.TaskPlatform("kling"), map[int][]string{
		channelID: {
			first.GetUpstreamTaskID(),
			second.GetUpstreamTaskID(),
		},
	}, map[string]*model.Task{
		first.GetUpstreamTaskID():  first,
		second.GetUpstreamTaskID(): second,
	})

	require.ErrorIs(t, err, context.DeadlineExceeded)
	assert.Equal(t, 1, adaptor.fetchCount())
}

func TestUpdateVideoTasksCanSkipPollingSleepPerChannel(t *testing.T) {
	truncate(t)

	const channelID = 102
	seedTaskPollingChannel(t, channelID, true)
	first := seedPollingTask(t, channelID, "task_public_3", "upstream_3")
	second := seedPollingTask(t, channelID, "task_public_4", "upstream_4")

	adaptor := &taskPollingFetchAdaptor{}
	previousFactory := GetTaskAdaptorFunc
	GetTaskAdaptorFunc = func(constant.TaskPlatform) TaskPollingAdaptor { return adaptor }
	t.Cleanup(func() { GetTaskAdaptorFunc = previousFactory })

	ctx, cancel := context.WithTimeout(context.Background(), 500*time.Millisecond)
	defer cancel()

	err := UpdateVideoTasks(ctx, constant.TaskPlatform("kling"), map[int][]string{
		channelID: {
			first.GetUpstreamTaskID(),
			second.GetUpstreamTaskID(),
		},
	}, map[string]*model.Task{
		first.GetUpstreamTaskID():  first,
		second.GetUpstreamTaskID(): second,
	})

	require.NoError(t, err)
	assert.Equal(t, 2, adaptor.fetchCount())
}

func TestVideoTaskStorageFailureDoesNotPublishUpstreamURLOrSettle(t *testing.T) {
	truncate(t)
	require.NoError(t, model.DB.AutoMigrate(&model.ProxyPoolChannelPsiphon{}))
	const userID, channelID = 502, 502
	seedUser(t, userID, 1_000)
	seedTaskPollingChannel(t, channelID, true)
	task := &model.Task{
		TaskID:    "task_storage_failure",
		Platform:  constant.TaskPlatform("kling"),
		UserId:    userID,
		ChannelId: channelID,
		Action:    constant.TaskActionGenerate,
		Status:    model.TaskStatusInProgress,
		Progress:  "30%",
		CreatedAt: time.Now().Unix(),
		UpdatedAt: time.Now().Unix(),
		PrivateData: model.TaskPrivateData{
			UpstreamTaskID: "upstream_storage_failure",
		},
	}
	require.NoError(t, model.DB.Create(task).Error)
	var channel model.Channel
	require.NoError(t, model.DB.First(&channel, channelID).Error)
	adaptor := &successfulVideoPollingAdaptor{resultURL: "http://127.0.0.1/video.mp4"}

	err := updateVideoSingleTask(context.Background(), adaptor, &channel, task.GetUpstreamTaskID(), map[string]*model.Task{
		task.GetUpstreamTaskID(): task,
	})

	require.NoError(t, err)
	var stored model.Task
	require.NoError(t, model.DB.First(&stored, task.ID).Error)
	assert.EqualValues(t, model.TaskStatusFailure, stored.Status)
	assert.Empty(t, stored.GetResultURL())
	assert.NotContains(t, stored.FailReason, "127.0.0.1")
	assert.Zero(t, adaptor.settleCalls)
}

func TestUpdateVideoTasksDefaultSleepDoesNotBlockOtherChannels(t *testing.T) {
	truncate(t)

	const firstChannelID = 201
	const secondChannelID = 202
	seedTaskPollingChannel(t, firstChannelID, false)
	seedTaskPollingChannel(t, secondChannelID, false)
	firstChannelFirst := seedPollingTask(t, firstChannelID, "task_public_5", "upstream_a_1")
	firstChannelSecond := seedPollingTask(t, firstChannelID, "task_public_6", "upstream_a_2")
	secondChannelFirst := seedPollingTask(t, secondChannelID, "task_public_7", "upstream_b_1")
	secondChannelSecond := seedPollingTask(t, secondChannelID, "task_public_8", "upstream_b_2")

	adaptor := &taskPollingFetchAdaptor{}
	previousFactory := GetTaskAdaptorFunc
	GetTaskAdaptorFunc = func(constant.TaskPlatform) TaskPollingAdaptor { return adaptor }
	t.Cleanup(func() { GetTaskAdaptorFunc = previousFactory })

	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()

	err := UpdateVideoTasks(ctx, constant.TaskPlatform("kling"), map[int][]string{
		firstChannelID: {
			firstChannelFirst.GetUpstreamTaskID(),
			firstChannelSecond.GetUpstreamTaskID(),
		},
		secondChannelID: {
			secondChannelFirst.GetUpstreamTaskID(),
			secondChannelSecond.GetUpstreamTaskID(),
		},
	}, map[string]*model.Task{
		firstChannelFirst.GetUpstreamTaskID():   firstChannelFirst,
		firstChannelSecond.GetUpstreamTaskID():  firstChannelSecond,
		secondChannelFirst.GetUpstreamTaskID():  secondChannelFirst,
		secondChannelSecond.GetUpstreamTaskID(): secondChannelSecond,
	})

	require.ErrorIs(t, err, context.DeadlineExceeded)
	assert.ElementsMatch(t, []string{"upstream_a_1", "upstream_b_1"}, adaptor.fetchedTaskIDs())
}

func TestUpdateVideoTasksSlowChannelDoesNotBlockOtherChannels(t *testing.T) {
	truncate(t)

	const slowChannelID = 251
	const fastChannelID = 252
	seedTaskPollingChannel(t, slowChannelID, false)
	seedTaskPollingChannel(t, fastChannelID, true)
	slowTask := seedPollingTask(t, slowChannelID, "task_public_slow", "upstream_slow_1")
	fastFirst := seedPollingTask(t, fastChannelID, "task_public_fast_1", "upstream_fast_parallel_1")
	fastSecond := seedPollingTask(t, fastChannelID, "task_public_fast_2", "upstream_fast_parallel_2")

	adaptor := &taskPollingFetchAdaptor{
		fetched:      make(chan string, 4),
		blockTaskID:  slowTask.GetUpstreamTaskID(),
		blockStarted: make(chan struct{}),
		releaseBlock: make(chan struct{}),
	}
	var releaseOnce sync.Once
	releaseBlockedTask := func() {
		releaseOnce.Do(func() {
			close(adaptor.releaseBlock)
		})
	}
	t.Cleanup(releaseBlockedTask)
	previousFactory := GetTaskAdaptorFunc
	GetTaskAdaptorFunc = func(constant.TaskPlatform) TaskPollingAdaptor { return adaptor }
	t.Cleanup(func() { GetTaskAdaptorFunc = previousFactory })

	errCh := make(chan error, 1)
	gopool.Go(func() {
		errCh <- UpdateVideoTasks(context.Background(), constant.TaskPlatform("kling"), map[int][]string{
			slowChannelID: {
				slowTask.GetUpstreamTaskID(),
			},
			fastChannelID: {
				fastFirst.GetUpstreamTaskID(),
				fastSecond.GetUpstreamTaskID(),
			},
		}, map[string]*model.Task{
			slowTask.GetUpstreamTaskID():   slowTask,
			fastFirst.GetUpstreamTaskID():  fastFirst,
			fastSecond.GetUpstreamTaskID(): fastSecond,
		})
	})

	select {
	case <-adaptor.blockStarted:
	case <-time.After(500 * time.Millisecond):
		t.Fatal("slow channel did not start blocking")
	}

	require.Eventually(t, func() bool {
		fetchedTaskIDs := adaptor.fetchedTaskIDs()
		return len(fetchedTaskIDs) == 2 &&
			fetchedTaskIDs[0] == fastFirst.GetUpstreamTaskID() &&
			fetchedTaskIDs[1] == fastSecond.GetUpstreamTaskID()
	}, 500*time.Millisecond, 10*time.Millisecond)

	releaseBlockedTask()
	require.NoError(t, <-errCh)
	assert.ElementsMatch(t, []string{
		slowTask.GetUpstreamTaskID(),
		fastFirst.GetUpstreamTaskID(),
		fastSecond.GetUpstreamTaskID(),
	}, adaptor.fetchedTaskIDs())
}

func TestUpdateVideoTasksMixedChannelSleepSettings(t *testing.T) {
	truncate(t)

	const sleepyChannelID = 301
	const fastChannelID = 302
	seedTaskPollingChannel(t, sleepyChannelID, false)
	seedTaskPollingChannel(t, fastChannelID, true)
	sleepyFirst := seedPollingTask(t, sleepyChannelID, "task_public_9", "upstream_sleepy_1")
	sleepySecond := seedPollingTask(t, sleepyChannelID, "task_public_10", "upstream_sleepy_2")
	fastFirst := seedPollingTask(t, fastChannelID, "task_public_11", "upstream_fast_1")
	fastSecond := seedPollingTask(t, fastChannelID, "task_public_12", "upstream_fast_2")

	adaptor := &taskPollingFetchAdaptor{}
	previousFactory := GetTaskAdaptorFunc
	GetTaskAdaptorFunc = func(constant.TaskPlatform) TaskPollingAdaptor { return adaptor }
	t.Cleanup(func() { GetTaskAdaptorFunc = previousFactory })

	ctx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
	defer cancel()

	err := UpdateVideoTasks(ctx, constant.TaskPlatform("kling"), map[int][]string{
		sleepyChannelID: {
			sleepyFirst.GetUpstreamTaskID(),
			sleepySecond.GetUpstreamTaskID(),
		},
		fastChannelID: {
			fastFirst.GetUpstreamTaskID(),
			fastSecond.GetUpstreamTaskID(),
		},
	}, map[string]*model.Task{
		sleepyFirst.GetUpstreamTaskID():  sleepyFirst,
		sleepySecond.GetUpstreamTaskID(): sleepySecond,
		fastFirst.GetUpstreamTaskID():    fastFirst,
		fastSecond.GetUpstreamTaskID():   fastSecond,
	})

	require.ErrorIs(t, err, context.DeadlineExceeded)
	assert.ElementsMatch(t, []string{"upstream_sleepy_1", "upstream_fast_1", "upstream_fast_2"}, adaptor.fetchedTaskIDs())
}

func TestUpdateSunoTasksStalePollsRefundExactlyOnce(t *testing.T) {
	truncate(t)

	const userID, tokenID, channelID = 401, 401, 401
	const initialUserQuota, initialTokenQuota, taskQuota = 10_000, 6_000, 2_500
	const publicTaskID, upstreamTaskID = "suno_public_refund_once", "suno_upstream_refund_once"

	seedUser(t, userID, initialUserQuota)
	holdID, err := model.BeginWalletTransferHold(userID)
	require.NoError(t, err)
	seedToken(t, tokenID, userID, "sk-suno-refund-once", initialTokenQuota)
	baseURL := "https://suno.invalid"
	require.NoError(t, model.DB.Create(&model.Channel{
		Id:      channelID,
		Type:    constant.ChannelTypeSunoAPI,
		Name:    "suno_refund_once",
		Key:     "sk-suno-channel",
		Status:  common.ChannelStatusEnabled,
		BaseURL: &baseURL,
	}).Error)

	task := makeTask(userID, channelID, taskQuota, tokenID, BillingSourceWallet, 0)
	task.TaskID = publicTaskID
	task.Platform = constant.TaskPlatformSuno
	task.Status = model.TaskStatusInProgress
	task.Progress = "50%"
	task.SubmitTime = time.Now().Unix()
	task.PrivateData.UpstreamTaskID = upstreamTaskID
	task.PrivateData.WalletHoldID = holdID
	require.NoError(t, model.DB.Create(task).Error)

	var firstPollTask model.Task
	var staleSecondPollTask model.Task
	require.NoError(t, model.DB.First(&firstPollTask, task.ID).Error)
	require.NoError(t, model.DB.First(&staleSecondPollTask, task.ID).Error)

	adaptor := &sunoFailurePollingAdaptor{failReason: "upstream failed"}
	previousFactory := GetTaskAdaptorFunc
	GetTaskAdaptorFunc = func(constant.TaskPlatform) TaskPollingAdaptor { return adaptor }
	t.Cleanup(func() { GetTaskAdaptorFunc = previousFactory })

	require.NoError(t, updateSunoTasks(context.Background(), channelID, []string{upstreamTaskID}, map[string]*model.Task{
		upstreamTaskID: &firstPollTask,
	}))
	require.NoError(t, updateSunoTasks(context.Background(), channelID, []string{upstreamTaskID}, map[string]*model.Task{
		upstreamTaskID: &staleSecondPollTask,
	}))

	var reloaded model.Task
	require.NoError(t, model.DB.First(&reloaded, task.ID).Error)
	assert.EqualValues(t, model.TaskStatusFailure, reloaded.Status)
	assert.Zero(t, reloaded.Quota)
	assert.Equal(t, initialUserQuota+taskQuota, getUserQuota(t, userID))
	assert.Equal(t, initialTokenQuota+taskQuota, getTokenRemainQuota(t, tokenID))
	assert.Equal(t, int64(1), countLogs(t))
	var hold model.WalletTransferHold
	require.NoError(t, model.DB.First(&hold, "id = ?", holdID).Error)
	require.Equal(t, "resolved", hold.State)
}

func TestSunoFailureIntentSurvivesAccountingFailureAndIsRetried(t *testing.T) {
	truncate(t)
	const userID, tokenID, channelID = 405, 405, 405
	const upstreamID = "suno_refund_recovery"
	seedUser(t, userID, 70)
	seedToken(t, tokenID, userID, "suno-recovery-token", 70)
	baseURL := "https://suno.invalid"
	require.NoError(t, model.DB.Create(&model.Channel{Id: channelID, Type: constant.ChannelTypeSunoAPI, Name: "recovery", Key: "key", Status: common.ChannelStatusEnabled, BaseURL: &baseURL, UsedQuota: 30}).Error)
	seedChargedAccounting(t, userID, channelID, tokenID, 30, 1)
	holdID, err := model.BeginWalletTransferHold(userID)
	require.NoError(t, err)
	task := makeTask(userID, channelID, 30, tokenID, BillingSourceWallet, 0)
	task.TaskID = "public_recovery"
	task.Platform = constant.TaskPlatformSuno
	task.Status = model.TaskStatusInProgress
	task.SubmitTime = time.Now().Unix()
	task.PrivateData.UpstreamTaskID = upstreamID
	task.PrivateData.WalletHoldID = holdID
	require.NoError(t, model.DB.Create(task).Error)
	adaptor := &sunoFailurePollingAdaptor{failReason: "upstream failed"}
	previousFactory := GetTaskAdaptorFunc
	GetTaskAdaptorFunc = func(constant.TaskPlatform) TaskPollingAdaptor { return adaptor }
	t.Cleanup(func() { GetTaskAdaptorFunc = previousFactory })
	require.NoError(t, model.DB.Exec(`CREATE TRIGGER fail_suno_recovery BEFORE UPDATE ON tokens BEGIN SELECT RAISE(ABORT, 'injected'); END;`).Error)
	t.Cleanup(func() { model.DB.Exec("DROP TRIGGER IF EXISTS fail_suno_recovery") })
	require.NoError(t, updateSunoTasks(context.Background(), channelID, []string{upstreamID}, map[string]*model.Task{upstreamID: task}))
	var stored model.Task
	require.NoError(t, model.DB.First(&stored, task.ID).Error)
	require.EqualValues(t, model.TaskStatusFailure, stored.Status)
	require.True(t, stored.RefundPending)
	require.Equal(t, 30, stored.Quota)
	require.Equal(t, 70, getUserQuota(t, userID))
	require.Error(t, model.ResolveWalletTransferHold(userID, holdID, 0))
	require.NoError(t, model.DB.Exec("DROP TRIGGER fail_suno_recovery").Error)
	RunTaskPollingOnce(context.Background(), nil)
	require.NoError(t, model.DB.First(&stored, task.ID).Error)
	require.False(t, stored.RefundPending)
	require.Zero(t, stored.Quota)
	require.Equal(t, 100, getUserQuota(t, userID))
	require.Equal(t, 100, getTokenRemainQuota(t, tokenID))
	var hold model.WalletTransferHold
	require.NoError(t, model.DB.First(&hold, "id = ?", holdID).Error)
	require.Equal(t, "resolved", hold.State)
}

func TestRunTaskPollingOnceDoesNotRefundHistoricalFailedTask(t *testing.T) {
	truncate(t)

	const userID, initialQuota, taskQuota = 402, 10_000, 1_200
	seedUser(t, userID, initialQuota)

	task := makeTask(userID, 0, taskQuota, 0, BillingSourceWallet, 0)
	task.TaskID = "historical_failed_already_refunded"
	task.Status = model.TaskStatusFailure
	task.Progress = "100%"
	task.SubmitTime = time.Now().Add(-90 * 24 * time.Hour).Unix()
	task.UpdatedAt = time.Now().Add(-time.Minute).Unix()
	require.NoError(t, model.DB.Create(task).Error)

	previousFactory := GetTaskAdaptorFunc
	GetTaskAdaptorFunc = func(constant.TaskPlatform) TaskPollingAdaptor {
		return &taskPollingFetchAdaptor{}
	}
	t.Cleanup(func() { GetTaskAdaptorFunc = previousFactory })

	summary := RunTaskPollingOnce(context.Background(), nil)

	assert.Zero(t, summary.UnfinishedTasks)
	assert.Equal(t, initialQuota, getUserQuota(t, userID))
	assert.Equal(t, taskQuota, getTaskQuota(t, task.ID))
	assert.Equal(t, int64(0), countLogs(t))
}

func TestSweepTimedOutTasksHonorsRefundRolloutBoundary(t *testing.T) {
	truncate(t)

	const (
		userID          = 403
		initialQuota    = 10_000
		legacyTaskQuota = 1_800
		modernTaskQuota = 1_200
	)
	seedUser(t, userID, initialQuota)

	legacyTask := makeTask(userID, 0, legacyTaskQuota, 0, BillingSourceWallet, 0)
	legacyTask.TaskID = "legacy_timeout_without_refund"
	legacyTask.Progress = "50%"
	legacyTask.SubmitTime = 1771718399 // 2026-02-21 23:59:59 UTC
	require.NoError(t, model.DB.Create(legacyTask).Error)

	modernTask := makeTask(userID, 0, modernTaskQuota, 0, BillingSourceWallet, 0)
	modernTask.TaskID = "modern_timeout_with_refund"
	modernTask.Progress = "50%"
	modernTask.SubmitTime = 1771718400 // 2026-02-22 00:00:00 UTC
	require.NoError(t, model.DB.Create(modernTask).Error)

	previousTimeout := constant.TaskTimeoutMinutes
	constant.TaskTimeoutMinutes = 1
	t.Cleanup(func() { constant.TaskTimeoutMinutes = previousTimeout })

	sweepTimedOutTasks(context.Background())

	var reloadedLegacy model.Task
	var reloadedModern model.Task
	require.NoError(t, model.DB.First(&reloadedLegacy, legacyTask.ID).Error)
	require.NoError(t, model.DB.First(&reloadedModern, modernTask.ID).Error)
	assert.EqualValues(t, model.TaskStatusFailure, reloadedLegacy.Status)
	assert.EqualValues(t, model.TaskStatusFailure, reloadedModern.Status)
	assert.Zero(t, reloadedLegacy.Quota)
	assert.Zero(t, reloadedModern.Quota)
	assert.Contains(t, reloadedLegacy.FailReason, "旧系统遗留任务")
	assert.Contains(t, reloadedModern.FailReason, "任务超时")
	assert.Equal(t, initialQuota+modernTaskQuota, getUserQuota(t, userID))
	assert.Equal(t, int64(1), countLogs(t))
}

func TestBulkPollingFailureDoesNotOverwriteTerminalTask(t *testing.T) {
	truncate(t)
	seedUser(t, 407, 100)
	task := makeTask(407, 0, 30, 0, BillingSourceWallet, 0)
	task.Status = model.TaskStatusSuccess
	require.NoError(t, model.DB.Create(task).Error)
	require.NoError(t, model.TaskBulkUpdateByID([]int64{task.ID}, map[string]any{"status": model.TaskStatusFailure, "progress": "100%"}))
	var stored model.Task
	require.NoError(t, model.DB.First(&stored, task.ID).Error)
	require.EqualValues(t, model.TaskStatusSuccess, stored.Status)
	require.Equal(t, 30, stored.Quota)
}

func TestTimedOutHeldTaskRetainsFundsUntilProviderOutcomeIsKnown(t *testing.T) {
	truncate(t)
	const userID = 406
	seedUser(t, userID, 70)
	hold, err := model.BeginWalletTransferHold(userID)
	require.NoError(t, err)
	task := makeTask(userID, 0, 30, 0, BillingSourceWallet, 0)
	task.TaskID = "held_uncertain_timeout"
	task.Status = model.TaskStatusInProgress
	task.Progress = "50%"
	task.SubmitTime = time.Now().Add(-time.Hour).Unix()
	task.PrivateData.WalletHoldID = hold
	require.NoError(t, model.DB.Create(task).Error)
	previousTimeout := constant.TaskTimeoutMinutes
	constant.TaskTimeoutMinutes = 1
	t.Cleanup(func() { constant.TaskTimeoutMinutes = previousTimeout })
	sweepTimedOutTasks(context.Background())
	var stored model.Task
	require.NoError(t, model.DB.First(&stored, task.ID).Error)
	require.EqualValues(t, model.TaskStatusFailure, stored.Status)
	require.True(t, stored.PrivateData.WalletHoldNeedsReview)
	require.False(t, stored.RefundPending)
	require.Equal(t, 30, stored.Quota)
	require.Equal(t, 70, getUserQuota(t, userID))
	var held model.WalletTransferHold
	require.NoError(t, model.DB.First(&held, "id = ?", hold).Error)
	require.Equal(t, "open", held.State)
	recoverPendingHeldTaskRefunds(context.Background())
	require.Equal(t, 70, getUserQuota(t, userID))
}

func TestTaskWalletHoldReleaseAndReview(t *testing.T) {
	truncate(t)
	require.NoError(t, model.DB.AutoMigrate(&model.WalletTransferHold{}))
	seedUser(t, 980, 100)
	t.Cleanup(func() { model.DB.Where("user_id = ?", 980).Delete(&model.WalletTransferHold{}) })
	id, err := model.BeginWalletTransferHold(980)
	require.NoError(t, err)
	task := makeTask(980, 0, 0, 0, BillingSourceWallet, 0)
	task.PrivateData.WalletHoldID = id
	task.PrivateData.WalletHoldNeedsReview = true
	releaseTaskWalletHold(context.Background(), task)
	var hold model.WalletTransferHold
	require.NoError(t, model.DB.First(&hold, "id = ?", id).Error)
	require.Equal(t, "open", hold.State)
	task.PrivateData.WalletHoldNeedsReview = false
	releaseTaskWalletHold(context.Background(), task)
	require.NoError(t, model.DB.First(&hold, "id = ?", id).Error)
	require.Equal(t, "resolved", hold.State)
}

func TestLegacyTaskGuardProtectsTerminalSettlementWindow(t *testing.T) {
	truncate(t)
	require.NoError(t, model.DB.AutoMigrate(&model.Redemption{}, &model.UserBalancePackage{}))
	seedUser(t, 981, 100)
	t.Cleanup(func() { model.DB.Unscoped().Where("user_id = ?", 981).Delete(&model.Redemption{}) })
	task := makeTask(981, 0, 10, 0, BillingSourceWallet, 0)
	require.NoError(t, model.DB.Create(task).Error)
	id, err := beginLegacyTaskWalletHold(task)
	require.NoError(t, err)
	require.NotEmpty(t, id)
	require.NoError(t, model.DB.Model(task).Update("status", model.TaskStatusSuccess).Error)
	_, err = model.CreateResellerBalanceCodes(981, 10, 1, "while-settling")
	require.Error(t, err)
	releaseLegacyTaskWalletHold(context.Background(), task, id)
	_, err = model.CreateResellerBalanceCodes(981, 10, 1, "settled")
	require.NoError(t, err)
}
