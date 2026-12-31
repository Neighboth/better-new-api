package controller

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/service"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type channelTestTransport func(*http.Request) (*http.Response, error)

func (f channelTestTransport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

type channelTestDeadlineTransport struct {
	base      http.RoundTripper
	deadlines chan<- time.Time
}

func (t channelTestDeadlineTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	if deadline, ok := r.Context().Deadline(); ok {
		select {
		case t.deadlines <- deadline:
		default:
		}
	}
	return t.base.RoundTrip(r)
}

func TestChannelMediaWaitsBeyondFiveMinutesWithSeparateSubmissionBudget(t *testing.T) {
	service.InitHttpClient()
	client := service.GetHttpClient()
	previous := *client
	t.Cleanup(func() { *client = previous })
	synctest.Test(t, func(t *testing.T) {
		started := time.Now()
		var submitBudget, pollBudget time.Duration
		client.Timeout = time.Second // A dashboard test must not inherit a shorter normal relay timeout.
		client.Transport = channelTestTransport(func(r *http.Request) (*http.Response, error) {
			deadline, bounded := r.Context().Deadline()
			require.True(t, bounded)
			body := `{"id":"video-job","status":"running"}`
			if r.Method == http.MethodPost {
				submitBudget = time.Until(deadline)
			} else {
				pollBudget = time.Until(deadline)
				if time.Since(started) >= 6*time.Minute {
					body = `{"id":"video-job","status":"done","output":{"url":"https://cdn.example/video.mp4"}}`
				}
			}
			return &http.Response{StatusCode: 200, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(body))}, nil
		})
		channel := &model.Channel{Type: constant.ChannelTypeAepi, Key: "fixture", BaseURL: common.GetPointer("https://provider.example")}
		result := testAepiChannel(context.Background(), channel, 1, "seedance-2.0-fast", "openai-video", time.Now())
		require.NoError(t, result.localErr)
		assert.Contains(t, result.message, "https://cdn.example/video.mp4")
		assert.LessOrEqual(t, submitBudget, 2*time.Minute)
		assert.Greater(t, pollBudget, 0*time.Second)
		assert.LessOrEqual(t, pollBudget, time.Minute)
		assert.Equal(t, time.Second, client.Timeout, "cached client must remain unchanged")
	})
}

func TestChannelCancellationReachesPendingProviderRequest(t *testing.T) {
	started, canceled := make(chan struct{}), make(chan struct{})
	release := make(chan struct{})
	provider := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.Copy(io.Discard, r.Body)
		close(started)
		select {
		case <-r.Context().Done():
			close(canceled)
		case <-release:
		}
	}))
	defer provider.Close()
	defer close(release)
	service.InitHttpClient()
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	done := make(chan testResult, 1)
	go func() {
		done <- testAepiChannel(ctx, &model.Channel{Type: constant.ChannelTypeAepi, Key: "fixture", BaseURL: &provider.URL}, 1, "seedance-2.0-fast", "openai-video", time.Now())
	}()
	select {
	case <-started:
	case <-time.After(5 * time.Second):
		t.Fatal("provider not reached")
	}
	cancel()
	select {
	case <-canceled:
	case <-time.After(5 * time.Second):
		t.Fatal("provider request was not canceled")
	}
	select {
	case result := <-done:
		require.ErrorIs(t, result.localErr, context.Canceled)
	case <-time.After(5 * time.Second):
		t.Fatal("test did not stop")
	}
}

func TestChannelHandlerDoesNotPublishSuccessAfterCancellation(t *testing.T) {
	db := setupModelListControllerTestDB(t)
	oldCache := common.MemoryCacheEnabled
	common.MemoryCacheEnabled = false
	t.Cleanup(func() { common.MemoryCacheEnabled = oldCache })
	channel := &model.Channel{Type: constant.ChannelTypeAepi, Key: "fixture", Models: "seedance-2.0-fast", BaseURL: common.GetPointer("https://provider.example")}
	require.NoError(t, db.Create(channel).Error)
	service.InitHttpClient()
	client := service.GetHttpClient()
	previous := *client
	t.Cleanup(func() { *client = previous })
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	client.Transport = channelTestTransport(func(r *http.Request) (*http.Response, error) {
		cancel()
		return &http.Response{StatusCode: 200, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(`{"id":"job","status":"done","output":{"url":"https://cdn.example/video.mp4"}}`))}, nil
	})
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Set("id", 7)
	c.Params = gin.Params{{Key: "id", Value: fmt.Sprint(channel.Id)}}
	c.Request = httptest.NewRequest(http.MethodGet, "/api/channel/test/1?model=seedance-2.0-fast", nil).WithContext(ctx)
	TestChannel(c)
	var response struct {
		Success   bool   `json:"success"`
		ErrorCode string `json:"error_code"`
	}
	require.NoError(t, common.Unmarshal(w.Body.Bytes(), &response))
	assert.False(t, response.Success)
	assert.Equal(t, "test_canceled", response.ErrorCode)
}

func TestChannelTestBudgetsAreModalitySpecific(t *testing.T) {
	openAI := &model.Channel{Type: constant.ChannelTypeOpenAI}
	tests := []struct {
		name     string
		channel  *model.Channel
		model    string
		endpoint string
		want     time.Duration
	}{
		{name: "ordinary chat", channel: openAI, model: "gpt-4o-mini", endpoint: "openai", want: 3 * time.Minute},
		{name: "image endpoint", channel: openAI, model: "gpt-image", endpoint: "image-generation", want: 8 * time.Minute},
		{name: "audio endpoint", channel: openAI, model: "whisper-1", endpoint: "audio-transcription", want: 5 * time.Minute},
		{name: "video endpoint", channel: openAI, model: "sora", endpoint: "openai-video", want: 15 * time.Minute},
		{name: "video model without endpoint", channel: openAI, model: "veo-3", endpoint: "openai", want: 15 * time.Minute},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			assert.Equal(t, tc.want, channelTestBudget(tc.channel, tc.model, tc.endpoint))
		})
	}
}

func TestOrdinaryOpenAIChannelTestCancelsPendingProviderRequest(t *testing.T) {
	db := setupModelListControllerTestDB(t)
	require.NoError(t, db.Create(&model.User{
		Id: 7, Username: "channel-test-user", AffCode: "channel-test-aff-code",
		Group: "default", Role: common.RoleCommonUser, Status: common.UserStatusEnabled,
		AuthVersion: 1, Quota: 1_000_000_000,
	}).Error)

	service.InitHttpClient()
	client := service.GetHttpClient()
	previousClient := *client
	t.Cleanup(func() { *client = previousClient })

	deadlineSeen := make(chan time.Time, 1)
	client.Transport = channelTestDeadlineTransport{base: http.DefaultTransport, deadlines: deadlineSeen}
	providerStarted := make(chan struct{})
	providerCanceled := make(chan struct{})
	provider := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.Copy(io.Discard, r.Body)
		close(providerStarted)
		<-r.Context().Done()
		close(providerCanceled)
	}))
	defer provider.Close()

	channel := &model.Channel{
		Id: 947, Type: constant.ChannelTypeOpenAI, Key: "provider-fixture",
		BaseURL: &provider.URL, Models: "gpt-4o-mini", Group: "default",
		Status: common.ChannelStatusEnabled,
	}
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	resultCh := make(chan testResult, 1)
	go func() {
		resultCh <- testChannel(ctx, channel, 7, "gpt-4o-mini", "openai", false)
	}()

	select {
	case <-providerStarted:
	case <-time.After(5 * time.Second):
		t.Fatal("ordinary OpenAI test did not reach provider")
	}
	var deadline time.Time
	select {
	case deadline = <-deadlineSeen:
	case <-time.After(5 * time.Second):
		t.Fatal("ordinary OpenAI provider request did not carry a bounded context")
	}
	remaining := time.Until(deadline)
	assert.Greater(t, remaining, 2*time.Minute+50*time.Second)
	assert.LessOrEqual(t, remaining, 3*time.Minute)

	cancel()
	select {
	case <-providerCanceled:
	case <-time.After(5 * time.Second):
		t.Fatal("ordinary OpenAI provider request was not canceled")
	}
	select {
	case result := <-resultCh:
		require.Error(t, result.localErr)
		assert.Contains(t, result.localErr.Error(), context.Canceled.Error())
	case <-time.After(5 * time.Second):
		t.Fatal("ordinary OpenAI test did not settle after cancellation")
	}
}
