package router

import (
	"encoding/base64"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/service"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestModelTelemetryAndOfficialStatusRoutes(t *testing.T) {
	engine, _ := dashboardRouterFixture(t)
	require.NoError(t, model.DB.AutoMigrate(&model.PerfTelemetry{}))
	require.NoError(t, model.InsertPerfTelemetry(t.Context(), []model.PerfTelemetry{{
		ID: "local-sample", Model: "example", Group: "auto", BucketTs: time.Now().Unix() / 3600 * 3600,
		Counters: model.TelemetryCounters{Requests: 12, Failed: 3},
	}}))
	admin := strings.Repeat("c", 32)
	require.NoError(t, model.DB.Create(&model.User{Id: 3, Role: common.RoleRootUser, Username: "admin", AffCode: "admin", AccessToken: &admin}).Error)
	get := func(path, token string) *httptest.ResponseRecorder {
		req := httptest.NewRequest("GET", "/api/model/"+path, nil)
		if token != "" {
			req.Header.Set("Authorization", "Bearer "+token)
		}
		w := httptest.NewRecorder()
		engine.ServeHTTP(w, req)
		return w
	}
	res := get("telemetry?model=example&group=auto&hours=2", "")
	require.Equal(t, http.StatusOK, res.Code)
	assert.Contains(t, res.Body.String(), `"requests":12`)
	assert.Equal(t, http.StatusBadRequest, get("telemetry", "").Code)
	assert.Equal(t, http.StatusBadRequest, get("status?provider=unknown", "").Code)
	common.OptionMap["HeaderNavModules"] = `{"pricing":{"requireAuth":true}}`
	for _, path := range []string{"telemetry?model=example", "status?provider=unknown"} {
		assert.Equal(t, http.StatusUnauthorized, get(path, "").Code, path)
	}
	common.OptionMap["HeaderNavModules"] = `{"pricing":false}`
	for _, path := range []string{"status/providers", "status/components?provider=unknown"} {
		assert.Equal(t, http.StatusUnauthorized, get(path, "").Code, path)
	}
	res = get("status/providers", admin)
	require.Equal(t, http.StatusOK, res.Code)
	assert.Contains(t, res.Body.String(), "status.deepseek.com")
	assert.Equal(t, http.StatusBadRequest, get("status/components?provider=unknown", admin).Code)
}

func TestLogPayloadMediaServesOnlyAuthorizedManifestAssets(t *testing.T) {
	t.Chdir(t.TempDir())
	engine, _ := dashboardRouterFixture(t)
	before := model.LOG_DB
	model.LOG_DB = model.DB
	t.Cleanup(func() { model.LOG_DB = before })
	require.NoError(t, model.DB.AutoMigrate(&model.Log{}, &model.LogPayloadRecord{}))
	owner, other, admin := strings.Repeat("a", 32), strings.Repeat("b", 32), strings.Repeat("c", 32)
	require.NoError(t, model.DB.Create(&[]model.User{
		{Id: 1, Username: "owner", AffCode: "owner", AccessToken: &owner},
		{Id: 2, Username: "other", AffCode: "other", AccessToken: &other},
		{Id: 3, Username: "admin", AffCode: "admin", Role: common.RoleRootUser, AccessToken: &admin},
	}).Error)
	require.NoError(t, model.DB.Create(&model.Log{Id: 42, UserId: 1, RequestId: "media-output"}).Error)
	const png = "iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAQAAAC1HAwCAAAAC0lEQVR42mP8/x8AAwMCAO+/i1EAAAAASUVORK5CYII="
	image, err := base64.StdEncoding.DecodeString(png)
	require.NoError(t, err)
	service.SaveRelayLogPayload("media-output", "image", []byte(`{"prompt":"blue"}`), []byte(`{"data":[{"b64_json":"`+png+`"}]}`), 200)
	payload, err := service.LoadRelayLogPayload("media-output")
	require.NoError(t, err)
	require.Len(t, payload.Media, 1)
	get := func(asset, token string) *httptest.ResponseRecorder {
		req := httptest.NewRequest("GET", "/api/log/42/payload/media/"+asset, nil)
		if token != "" {
			req.Header.Set("Authorization", "Bearer "+token)
		}
		w := httptest.NewRecorder()
		engine.ServeHTTP(w, req)
		return w
	}
	asset := payload.Media[0].ID
	assert.Equal(t, http.StatusUnauthorized, get(asset, "").Code)
	assert.Equal(t, http.StatusForbidden, get(asset, other).Code)
	assert.Equal(t, http.StatusNotFound, get("not-in-manifest", owner).Code)
	for _, token := range []string{owner, admin} {
		res := get(asset, token)
		require.Equal(t, http.StatusOK, res.Code)
		assert.Equal(t, "image/png", res.Header().Get("Content-Type"))
		assert.Contains(t, res.Header().Get("Cache-Control"), "no-store")
		assert.Equal(t, image, res.Body.Bytes())
	}
}

func TestDeepgramNativeRelayRequiresGatewayToken(t *testing.T) {
	engine, _ := dashboardRouterFixture(t)
	for _, tc := range []struct{ method, path string }{
		{"POST", "/v1/read"}, {"POST", "/v1/listen"}, {"POST", "/v1/speak"},
		{"GET", "/v1/listen"}, {"GET", "/v2/listen"}, {"GET", "/v1/speak"}, {"GET", "/v2/speak"},
		{"GET", "/v1/agent/converse"},
	} {
		w := httptest.NewRecorder()
		engine.ServeHTTP(w, httptest.NewRequest(tc.method, "/deepgram"+tc.path, nil))
		assert.Equal(t, http.StatusUnauthorized, w.Code, "%s %s", tc.method, tc.path)
	}
}

func TestDeepgramCallbackAndResultRoutes(t *testing.T) {
	engine, log := dashboardRouterFixture(t)
	require.NoError(t, model.DB.AutoMigrate(&model.DeepgramAsyncJob{}, &model.Token{}))
	require.NoError(t, model.DB.Create(&[]model.User{
		{Id: 21, Username: "listener", AffCode: "listener", Group: "default"},
		{Id: 22, Username: "another", AffCode: "another", Group: "default"},
	}).Error)
	keys := []string{strings.Repeat("d", 48), strings.Repeat("e", 48), strings.Repeat("f", 48)}
	for i, key := range keys {
		require.NoError(t, model.DB.Create(&model.Token{Id: 31 + i, UserId: 21 + i/2, Key: key, UnlimitedQuota: true}).Error)
	}
	const token = "syntheticCallbackPathToken"
	const secret = "syntheticCallbackPassword"
	job := &model.DeepgramAsyncJob{JobID: "dgjob_example", UserId: 21, TokenId: 31, ModelName: "nova-3", UpstreamRequestID: "req1",
		CallbackTokenHash: model.DeepgramCallbackDigest(token), CallbackSecretHash: model.DeepgramCallbackDigest(secret)}
	require.NoError(t, model.CreateDeepgramAsyncJob(job))
	get := func(key string) *httptest.ResponseRecorder {
		r := httptest.NewRequest("GET", "/deepgram/v1/jobs/"+job.JobID, nil)
		if key != "" {
			r.Header.Set("Authorization", "Bearer sk-"+key)
		}
		w := httptest.NewRecorder()
		engine.ServeHTTP(w, r)
		return w
	}
	post := func(password, body string) *httptest.ResponseRecorder {
		r := httptest.NewRequest("POST", "/deepgram/v1/callbacks/"+token, strings.NewReader(body))
		r.SetBasicAuth(job.JobID, password)
		w := httptest.NewRecorder()
		engine.ServeHTTP(w, r)
		return w
	}
	assert.Equal(t, http.StatusUnauthorized, get("").Code)
	assert.Equal(t, http.StatusUnauthorized, post("wrong", `{}`).Code)
	assert.NotContains(t, log.String(), token)
	oversized := httptest.NewRequest("POST", "/deepgram/v1/callbacks/"+token, nil)
	oversized.SetBasicAuth(job.JobID, secret)
	oversized.ContentLength = (32 << 20) + 1
	w := httptest.NewRecorder()
	engine.ServeHTTP(w, oversized)
	assert.Equal(t, http.StatusRequestEntityTooLarge, w.Code)
	assert.Equal(t, http.StatusBadRequest, post(secret, `{"request_id":"req1","results":{"text":"`+secret+`"}}`).Code)
	assert.Equal(t, http.StatusBadRequest, post(secret, `{"request_id":"req1","results":{"text":"\u0073yntheticCallbackPassword"}}`).Code)
	assert.Equal(t, http.StatusBadRequest, post(secret, `{"metadata":{"request_id":"req1"},"request_id":"other","results":{}}`).Code)
	assert.Equal(t, http.StatusBadRequest, post(secret, `{`).Code)
	assert.Equal(t, http.StatusBadRequest, post(secret, `{}`).Code)
	assert.Equal(t, http.StatusConflict, post(secret, `{"metadata":{"request_id":"other"},"results":{}}`).Code)
	require.Equal(t, http.StatusOK, post(secret, `{"metadata":{"request_id":"req1"},"results":{"text":"private transcript"}}`).Code)
	assert.Equal(t, http.StatusOK, post(secret, `{"metadata":{"request_id":"req1"},"results":{"text":"duplicate"}}`).Code)
	for _, key := range keys[1:] {
		assert.Equal(t, http.StatusNotFound, get(key).Code)
	}
	res := get(keys[0])
	require.Equal(t, http.StatusOK, res.Code, res.Body.String())
	assert.Contains(t, res.Header().Get("Cache-Control"), "no-store")
	assert.Contains(t, res.Body.String(), `"text":"private transcript"`)
	for _, value := range []string{"duplicate", secret, token, "channel_id", "token_id", job.CallbackSecretHash} {
		assert.NotContains(t, res.Body.String(), value)
	}
}

func TestDeepgramEarlyAndFailedCallbacksPreserveTerminalState(t *testing.T) {
	engine, _ := dashboardRouterFixture(t)
	require.NoError(t, model.DB.AutoMigrate(&model.DeepgramAsyncJob{}))
	job := &model.DeepgramAsyncJob{JobID: "dgjob_early", UserId: 12, TokenId: 13,
		CallbackTokenHash: model.DeepgramCallbackDigest("fixture-path"), CallbackSecretHash: model.DeepgramCallbackDigest("fixture-basic")}
	require.NoError(t, model.CreateDeepgramAsyncJob(job))
	post := func(body string) *httptest.ResponseRecorder {
		r := httptest.NewRequest("POST", "/deepgram/v1/callbacks/fixture-path", strings.NewReader(body))
		r.SetBasicAuth(job.JobID, "fixture-basic")
		w := httptest.NewRecorder()
		engine.ServeHTTP(w, r)
		return w
	}
	const failure = `{"request_id":"req2","err_code":"INVALID_AUDIO","err_msg":"bad audio"}`
	early := post(failure)
	assert.Equal(t, http.StatusServiceUnavailable, early.Code)
	assert.Equal(t, "2", early.Header().Get("Retry-After"))
	require.NoError(t, model.BindDeepgramRequestID(job.Id, "req2"))
	assert.Error(t, model.BindDeepgramRequestID(job.Id, "another"))
	require.Equal(t, http.StatusOK, post(failure).Code)
	assert.Equal(t, http.StatusOK, post(`{"request_id":"req2","results":{}}`).Code)
	saved, err := model.GetDeepgramAsyncJobForUser(job.JobID, 12)
	require.NoError(t, err)
	assert.Equal(t, model.DeepgramAsyncJobFailed, saved.Status)
	assert.JSONEq(t, failure, string(saved.Result))
}
