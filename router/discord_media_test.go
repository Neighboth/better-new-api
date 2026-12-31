package router

import (
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/controller"
	"github.com/QuantumNous/new-api/middleware"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/relay"
	"github.com/QuantumNous/new-api/service"
	"github.com/QuantumNous/new-api/setting"
	"github.com/QuantumNous/new-api/setting/ratio_setting"
	"github.com/QuantumNous/new-api/setting/system_setting"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const discordFrame = `"data:image/png;base64,iVBORw0KGgph"`
const discordRef = `"data:image/png;base64,iVBORw0KGgpi"`

func TestModelWindowTaskSubmissionReservesUnknownInputUntilCompletion(t *testing.T) {
	var calls atomic.Int32
	call := discordMediaRoutes(t, func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(202)
		_, _ = io.WriteString(w, `{"id":"job_fixture","status":"queued"}`)
	})
	require.NoError(t, model.DB.AutoMigrate(&model.ModelWindow{}))
	require.NoError(t, setting.SetModelWindows(`[{"group":"default","models":["seedance-2.0-fast"],"seconds":86400,"input":10}]`))
	t.Cleanup(func() { require.NoError(t, setting.SetModelWindows(`[]`)) })
	const body = `{"model":"seedance-2.0-fast","prompt":"blue"}`
	w := call("/v1/videos", body)
	require.Equal(t, 200, w.Code, w.Body.String())
	var task model.Task
	require.NoError(t, model.DB.First(&task).Error)
	assert.Equal(t, 200, call("/v1/videos/"+task.TaskID, "").Code)
	w = call("/v1/videos", body)
	assert.Equal(t, 429, w.Code, w.Body.String())
	assert.NotEmpty(t, w.Header().Get("Retry-After"))
	assert.EqualValues(t, 1, calls.Load())
	var row model.ModelWindow
	require.NoError(t, model.DB.First(&row).Error)
	assert.EqualValues(t, 1, row.Requests)
	assert.EqualValues(t, 10, row.Input)
	old := task.Status
	task.Status = model.TaskStatusFailure
	won, err := task.UpdateWithStatus(old)
	require.NoError(t, err)
	require.True(t, won)
	require.NoError(t, model.DB.First(&row).Error)
	assert.EqualValues(t, 1, row.Requests)
	assert.Zero(t, row.Input)
}

func TestModelWindowQueuedTaskCountsOnceAndReleasesTokensOnFailure(t *testing.T) {
	var calls atomic.Int32
	var pendingID int64
	call := discordMediaRoutes(t, func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		assert.Equal(t, "Bearer providerFixture", r.Header.Get("Authorization"))
		for _, task := range model.GetAllUnFinishSyncTasks(100) {
			assert.NotEqual(t, pendingID, task.ID, "poller cannot own an admission in progress")
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(202)
		_, _ = io.WriteString(w, `{"id":"job_queue","status":"queued"}`)
	})
	require.NoError(t, model.DB.AutoMigrate(&model.ModelWindow{}))
	require.NoError(t, model.DB.Model(&model.Token{}).Where("id = ?", 21).Update("name", "queue-fixture").Error)
	require.NoError(t, setting.SetModelWindows(`[{"group":"default","models":["seedance-2.0-fast"],"seconds":86400,"requests":2,"total":18}]`))
	t.Cleanup(func() { require.NoError(t, setting.SetModelWindows(`[]`)) })
	for i := range relay.AepiConcurrentSlots {
		require.NoError(t, model.DB.Create(&model.Task{UserId: 91, TaskID: fmt.Sprintf("slot_%d", i), Platform: constant.TaskPlatform(fmt.Sprint(constant.ChannelTypeAepi)), Status: model.TaskStatusInProgress, SubmitTime: time.Now().Unix()}).Error)
	}
	const body = `{"model":"seedance-2.0-fast","prompt":"blue"}`
	w := call("/v1/videos", body)
	require.Equal(t, 202, w.Code, w.Body.String())
	var parked model.Task
	require.NoError(t, model.DB.Where("status = ?", model.TaskStatusQueued).First(&parked).Error)
	require.NoError(t, model.DB.Model(&parked).Update("created_at", time.Now().Unix()-3600).Error)
	parked.PrivateData.EnqueuedAt = time.Now().Unix() - 3600
	require.NoError(t, parked.UpdatePrivateData())
	assert.Nil(t, relay.FindClaimableQueuedAepiTask())
	var row model.ModelWindow
	require.NoError(t, model.DB.First(&row).Error)
	assert.EqualValues(t, 1, row.Requests)
	assert.Zero(t, row.Total)
	w = call("/v1/videos", body)
	require.Equal(t, 202, w.Code, w.Body.String())
	var pending model.Task
	require.NoError(t, model.DB.Where("status = ?", model.TaskStatusQueued).First(&pending).Error)
	pendingID = pending.ID
	require.NoError(t, model.DB.Where("task_id = ?", "slot_0").Delete(&model.Task{}).Error)
	require.True(t, controller.AdmitQueuedAepiTaskOnce())
	assert.EqualValues(t, 1, calls.Load())
	require.NoError(t, model.DB.First(&row).Error)
	assert.EqualValues(t, 2, row.Requests)
	assert.EqualValues(t, 18, row.Total)
	var admitted model.Task
	require.NoError(t, model.DB.Where("task_id = ?", w.Header().Get("X-New-Api-Task-Id")).First(&admitted).Error)
	assert.Equal(t, "job_queue", admitted.GetUpstreamTaskID())
	assert.Equal(t, pendingID, admitted.ID, "the original row owns the hold throughout admission")
	require.Len(t, admitted.PrivateData.ModelWindows, 1)
	assert.Empty(t, admitted.PrivateData.EnqueuedRequest)
	assert.Equal(t, 91, admitted.ChannelId)
}

func discordMediaRoutes(t *testing.T, handler http.HandlerFunc) func(string, string, ...[2]string) *httptest.ResponseRecorder {
	t.Helper()
	oldDB, oldLog, oldCache := model.DB, model.LOG_DB, common.MemoryCacheEnabled
	t.Cleanup(func() { model.DB, model.LOG_DB, common.MemoryCacheEnabled = oldDB, oldLog, oldCache })
	setupRelayRouterTestDB(t)
	common.MemoryCacheEnabled = false
	require.NoError(t, model.DB.AutoMigrate(&model.Model{}, &model.Channel{}, &model.UserIPActivity{}, &model.Log{}, &model.Task{}, &model.VideoAsset{}, &model.WalletTransferHold{}, &model.WalletHoldEvent{}, &model.UserModelAlias{}, &model.ByogSetting{}, &model.ByogModel{}, &model.NotebookDeployment{}))
	prices, err := common.Marshal(ratio_setting.GetModelPriceCopy())
	require.NoError(t, err)
	require.NoError(t, ratio_setting.UpdateModelPriceByJSONString(`{"seedance-2.0-fast":0,"flux-2":0}`))
	t.Cleanup(func() { require.NoError(t, ratio_setting.UpdateModelPriceByJSONString(string(prices))) })
	provider := httptest.NewServer(handler)
	t.Cleanup(provider.Close)
	service.InitHttpClient()
	require.NoError(t, model.DB.Create(&model.User{Id: 91, Username: "fixture", DiscordId: "8", Group: "default", Quota: 1000000}).Error)
	require.NoError(t, model.DB.Create(&model.Token{Id: 21, Name: "discord-bot:8", UserId: 91, Key: "fixtureOptIn", RemainQuota: 1000000, ExpiredTime: -1}).Error)
	require.NoError(t, model.DB.Create(&model.Channel{Id: 91, Name: "fixture", Type: constant.ChannelTypeAepi, BaseURL: &provider.URL, Key: "providerFixture", Group: "default", Status: common.ChannelStatusEnabled, Models: "seedance-2.0-fast,flux-2"}).Error)
	for _, name := range []string{"seedance-2.0-fast", "flux-2"} {
		require.NoError(t, model.DB.Create(&model.Ability{ChannelId: 91, Model: name, Group: "default", Enabled: true}).Error)
	}
	engine := gin.New()
	engine.Use(middleware.BodyStorageCleanup())
	SetRelayRouter(engine)
	SetVideoRouter(engine)
	return func(path, body string, headers ...[2]string) *httptest.ResponseRecorder {
		method := http.MethodPost
		if body == "" {
			method = http.MethodGet
		}
		req := httptest.NewRequest(method, path, strings.NewReader(body))
		req.Header.Set("Authorization", "Bearer sk-fixtureOptIn")
		req.Header.Set("Content-Type", "application/json")
		for _, header := range headers {
			req.Header.Set(header[0], header[1])
		}
		rec := httptest.NewRecorder()
		engine.ServeHTTP(rec, req)
		return rec
	}
}

func TestVideoStorageStatusUsesCommittedResultAcrossAdaptors(t *testing.T) {
	call := discordMediaRoutes(t, func(w http.ResponseWriter, r *http.Request) {
		t.Error("reading a stored task should not poll the provider")
		w.WriteHeader(500)
	})
	const local = "/uploads/videos/91/committed.mp4"
	task := model.Task{TaskID: "task_storage", UserId: 91, ChannelId: 91, Platform: constant.TaskPlatform(fmt.Sprint(constant.ChannelTypeKling)), Status: model.TaskStatusSuccess, Progress: "100%"}
	task.PrivateData.VideoStorage = &model.VideoStorageJob{Attempts: 2}
	task.PrivateData.ResultURL = local
	task.SetData(model.VideoStorageResult{Status: "done", Duration: 5, Output: map[string]string{"url": local}})
	require.NoError(t, model.DB.Create(&task).Error)
	endpoint := "/v1/videos/" + task.TaskID
	response := call(endpoint, "")
	require.Equal(t, 200, response.Code, response.Body.String())
	assert.Contains(t, response.Body.String(), local)
	assert.Contains(t, response.Body.String(), `"seconds":"5"`)
	// Legacy storage failures retained the provider response, including signed URLs.
	task.Status, task.FailReason = model.TaskStatusFailure, "video storage failed"
	task.PrivateData = model.TaskPrivateData{}
	task.Data = []byte(`{"id":"job","status":"done","output":{"url":"/output?signature=private"},"data":{"task_result":{"videos":[{"url":"/output?signature=private"}]}}}`)
	task.PrivateData.ResultURL = "https://media.example/expired?signature=private"
	publicTask, err := common.Marshal(relay.TaskModel2Dto(&task))
	require.NoError(t, err)
	assert.NotContains(t, string(publicTask), "signature")
	require.NoError(t, task.Update())
	assert.NotContains(t, call(endpoint, "").Body.String(), "signature")
	task.Platform = constant.TaskPlatform(fmt.Sprint(constant.ChannelTypeAepi))
	require.NoError(t, task.Update())
	response = call("/v1/jobs/"+task.TaskID, "")
	require.Equal(t, 200, response.Code, response.Body.String())
	assert.NotContains(t, response.Body.String(), "signature")
	assert.Contains(t, response.Body.String(), task.FailReason)
}

func TestVideoStorageFullBeforeAepiSubmissionSkipsProvider(t *testing.T) {
	var calls atomic.Int32
	call := discordMediaRoutes(t, func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusAccepted)
		_, _ = io.WriteString(w, `{"id":"unexpected","status":"queued"}`)
	})
	require.NoError(t, model.DB.Create(&model.VideoAsset{UserId: 91, TaskId: "old", FileName: "old.mp4", Size: service.VideoMaxQuotaBytes(), ExpiresAt: time.Now().Unix() + 3600}).Error)
	w := call("/v1/videos", `{"model":"seedance-2.0-fast","prompt":"blue"}`)
	assert.Equal(t, http.StatusForbidden, w.Code, w.Body.String())
	assert.Contains(t, w.Body.String(), "Video storage quota is full")
	assert.Zero(t, calls.Load())
	assert.Empty(t, model.GetAllUnFinishSyncTasks(1))
}

func TestVideoStorageAepiRoutesResumeWithoutResubmitting(t *testing.T) {
	t.Chdir(t.TempDir())
	var submits, polls, downloads atomic.Int32
	const blob = "\x00\x00\x00\x18ftypisom"
	call := discordMediaRoutes(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/v1/jobs":
			submits.Add(1)
			w.WriteHeader(202)
			_, _ = io.WriteString(w, `{"id":"job_storage","status":"queued"}`)
		case "/v1/jobs/job_storage":
			polls.Add(1)
			_, _ = io.WriteString(w, `{"id":"job_storage","status":"done","duration":5,"output":{"url":"/result.mp4?signature=fixture"}}`)
		case "/result.mp4":
			assert.Equal(t, "fixture", r.URL.Query().Get("signature"))
			assert.Empty(t, r.Header.Get("Authorization"))
			if downloads.Add(1) == 1 {
				w.WriteHeader(http.StatusServiceUnavailable)
				return
			}
			w.Header().Set("Content-Type", "video/mp4")
			_, _ = io.WriteString(w, blob)
		default:
			t.Errorf("unexpected provider path %s", r.URL.Path)
			w.WriteHeader(400)
		}
	})
	require.NoError(t, model.DB.AutoMigrate(&model.ProxyPoolChannelPsiphon{}))
	fetch := system_setting.GetFetchSetting()
	saved, factory, limit := *fetch, service.GetTaskAdaptorFunc, constant.TaskQueryLimit
	t.Cleanup(func() { *fetch, service.GetTaskAdaptorFunc, constant.TaskQueryLimit = saved, factory, limit })
	fetch.EnableSSRFProtection = false // fixture is a loopback HTTP server
	constant.TaskQueryLimit = 10
	service.GetTaskAdaptorFunc = func(p constant.TaskPlatform) service.TaskPollingAdaptor { return relay.GetTaskAdaptor(p) }
	response := call("/v1/videos", `{"model":"seedance-2.0-fast","prompt":"blue"}`)
	require.Equal(t, 200, response.Code, response.Body.String())
	service.RunTaskPollingOnce(t.Context(), nil)
	var pending model.Task
	require.NoError(t, model.DB.First(&pending).Error)
	endpoint := "/v1/videos/" + pending.TaskID
	native := "/v1/jobs/" + pending.TaskID
	for _, path := range []string{endpoint, native} {
		response = call(path, "")
		require.Equal(t, 200, response.Code, response.Body.String())
		assert.NotContains(t, response.Body.String(), "signature")
		assert.Contains(t, response.Body.String(), `"progress":99`)
	}
	require.EqualValues(t, model.TaskStatusInProgress, pending.Status)
	assert.Zero(t, relay.AepiInflightCount(), "local storage backoff must not hold a generation slot")
	require.NoError(t, model.DB.Model(&pending).Update("video_storage_due", time.Now().Unix()-1).Error)
	service.RunTaskPollingOnce(t.Context(), nil)
	var completed model.Task
	require.NoError(t, model.DB.First(&completed, pending.ID).Error)
	require.EqualValues(t, model.TaskStatusSuccess, completed.Status)
	require.True(t, strings.HasPrefix(completed.GetResultURL(), "/uploads/videos/91/"))
	for _, path := range []string{endpoint, native} {
		response = call(path, "")
		require.Equal(t, 200, response.Code, response.Body.String())
		assert.NotContains(t, response.Body.String(), "signature")
		assert.Contains(t, response.Body.String(), completed.GetResultURL())
	}
	assert.Contains(t, call(endpoint, "").Body.String(), `"seconds":"5"`)
	assert.Equal(t, blob, call(endpoint+"/content", "").Body.String())
	assert.EqualValues(t, 1, submits.Load())
	assert.EqualValues(t, 1, polls.Load())
	assert.EqualValues(t, 2, downloads.Load())
}

func TestDiscordMediaRoutesPassFrameAndReferencesToProvider(t *testing.T) {
	t.Chdir(t.TempDir())
	var uploads atomic.Int32
	call := discordMediaRoutes(t, func(w http.ResponseWriter, r *http.Request) {
		assert.Equal(t, "Bearer providerFixture", r.Header.Get("Authorization"))
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/v1/uploads":
			uploads.Add(1)
			data, err := io.ReadAll(r.Body)
			assert.NoError(t, err)
			assert.True(t, string(data) == "\x89PNG\r\n\x1a\na" || string(data) == "\x89PNG\r\n\x1a\nb")
			if len(data) > 0 {
				_, _ = fmt.Fprintf(w, `{"id":"upload_%c"}`, data[len(data)-1])
			}
		case "/v1/jobs":
			var job map[string]any
			assert.NoError(t, common.DecodeJson(r.Body, &job))
			assert.Equal(t, "blue", job["prompt"])
			if job["model"] == "flux-2" {
				assert.Equal(t, "image_edit", job["operation"])
				assert.Equal(t, "upload_b", job["source"])
			} else {
				assert.Equal(t, "seedance-2.0-fast", job["model"])
				assert.Nil(t, job["source"], "image_url is an alias of the same start frame")
				assert.Equal(t, "upload_a", job["startFrame"])
				assert.Equal(t, []any{"upload_b"}, job["referenceImages"])
			}
			w.WriteHeader(202)
			_, _ = io.WriteString(w, `{"id":"job_fixture","status":"queued"}`)
		case "/v1/jobs/job_fixture":
			_, _ = io.WriteString(w, `{"id":"job_fixture","status":"done","output":{"url":"/result.png"}}`)
		default:
			t.Errorf("unexpected provider path %s", r.URL.Path)
			w.WriteHeader(400)
		}
	})
	video := call("/v1/videos", `{"model":"seedance-2.0-fast","prompt":"blue","start_frame":`+discordFrame+`,"image_url":`+discordFrame+`,"reference_images":[`+discordRef+`]}`)
	require.Equal(t, 200, video.Code, video.Body.String())
	assert.EqualValues(t, 2, uploads.Load())
	var task model.Task
	require.NoError(t, model.DB.First(&task).Error)
	assert.Equal(t, 91, task.UserId)
	assert.Equal(t, 21, task.PrivateData.TokenId)
	assert.Contains(t, video.Body.String(), task.TaskID)
	endpoint := "/v1/videos/" + task.TaskID
	status := call(endpoint, "")
	assert.Equal(t, 200, status.Code, status.Body.String())
	assert.Contains(t, status.Body.String(), `"status":"queued"`)
	// Simulate the storage worker committing its local asset after completion.
	const blob = "\x00\x00\x00\x18ftypisom"
	require.NoError(t, os.MkdirAll("uploads/videos/91", 0700))
	require.NoError(t, os.WriteFile("uploads/videos/91/test.mp4", []byte(blob), 0600))
	asset := model.VideoAsset{UserId: 91, TaskId: "job_fixture", Kind: "video", FileName: "test.mp4", Size: int64(len(blob)), ExpiresAt: time.Now().Unix() + 3600}
	require.NoError(t, model.DB.Create(&asset).Error)
	task.Status = model.TaskStatusSuccess
	task.PrivateData.ResultURL = "/uploads/videos/91/test.mp4"
	require.NoError(t, task.Update())
	assert.Contains(t, call(endpoint, "").Body.String(), `"status":"completed"`)
	content := call(endpoint+"/content", "")
	assert.Equal(t, 200, content.Code, content.Body.String())
	assert.Equal(t, blob, content.Body.String())
	require.NoError(t, model.DB.Model(&asset).Update("deleted", true).Error)
	assert.Equal(t, 404, call(endpoint+"/content", "").Code)
	image := call("/v1/images/generations", `{"model":"flux-2","prompt":"blue","n":1,"images":[`+discordRef+`]}`)
	require.Equal(t, 200, image.Code, image.Body.String())
	assert.Contains(t, image.Body.String(), "/result.png")
	assert.EqualValues(t, 3, uploads.Load())
}

func TestDiscordMediaRateLimitDoesNotReplayOrChangeIdentity(t *testing.T) {
	for _, tc := range []struct{ name, path, body string }{
		{"submit", "/v1/videos", `{"model":"seedance-2.0-fast","prompt":"blue"}`},
		{"upload", "/v1/videos", `{"model":"seedance-2.0-fast","prompt":"blue","reference_images":[` + discordRef + `]}`},
		{"image", "/v1/images/generations", `{"model":"flux-2","prompt":"blue","n":1}`},
		{"image-upload", "/v1/images/generations", `{"model":"flux-2","prompt":"blue","n":1,"images":[` + discordRef + `]}`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var hits atomic.Int32
			call := discordMediaRoutes(t, func(w http.ResponseWriter, r *http.Request) {
				hits.Add(1)
				if strings.Contains(tc.name, "upload") {
					assert.Equal(t, "/v1/uploads", r.URL.Path)
				} else {
					assert.Equal(t, "/v1/jobs", r.URL.Path)
				}
				w.Header().Set("Retry-After", "90001")
				w.WriteHeader(429)
				_, _ = io.WriteString(w, `{"error":{"message":"private fixture"}}`)
			})
			for attempt := range 2 {
				res := call(tc.path, tc.body)
				assert.Equal(t, 429, res.Code, res.Body.String())
				assert.Equal(t, "90001", res.Header().Get("Retry-After"))
				assert.NotContains(t, res.Body.String(), "private fixture")
				assert.EqualValues(t, attempt+1, hits.Load(), "one upstream attempt per explicit client request; no replay or cross-request cooldown")
			}
			var rows int64
			require.NoError(t, model.DB.Model(&model.Task{}).Count(&rows).Error)
			assert.Zero(t, rows)
		})
	}
}

func TestDiscordMediaAdmissionRefusesQueueAtCapacity(t *testing.T) {
	call := discordMediaRoutes(t, func(w http.ResponseWriter, r *http.Request) { t.Error("unexpected provider call"); w.WriteHeader(503) })
	for i := range relay.AepiConcurrentSlots {
		require.NoError(t, model.DB.Create(&model.Task{UserId: 91, TaskID: fmt.Sprintf("task_%d", i), Platform: constant.TaskPlatform(fmt.Sprint(constant.ChannelTypeAepi)), Status: model.TaskStatusInProgress, SubmitTime: time.Now().Unix(), Properties: model.Properties{OriginModelName: "seedance-2.0-fast"}}).Error)
	}
	res := call("/v1/videos", `{"model":"seedance-2.0-fast","prompt":"blue"}`)
	assert.Equal(t, http.StatusTooManyRequests, res.Code, res.Body.String())
	assert.NotEmpty(t, res.Header().Get("Retry-After"))
	var rows int64
	require.NoError(t, model.DB.Model(&model.Task{}).Count(&rows).Error)
	assert.EqualValues(t, relay.AepiConcurrentSlots, rows)
}

func TestDiscordMediaEmptyOutputIsNotAnImage(t *testing.T) {
	call := discordMediaRoutes(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPost {
			_, _ = io.WriteString(w, `{"id":"job_fixture","status":"queued"}`)
			return
		}
		_, _ = io.WriteString(w, `{"id":"job_fixture","status":"done","output":{}}`)
	})
	res := call("/v1/images/generations", `{"model":"flux-2","prompt":"blue"}`)
	assert.Equal(t, http.StatusBadGateway, res.Code, res.Body.String())
}
