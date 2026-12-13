package service

import (
	"context"
	"errors"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/setting/operation_setting"
	"github.com/QuantumNous/new-api/setting/system_setting"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func configureVideoDownloadTest(t *testing.T) {
	t.Helper()
	truncate(t)
	t.Chdir(t.TempDir())
	seedUserWithRole(t, 50, common.RoleCommonUser)
	fetchSetting := system_setting.GetFetchSetting()
	savedFetch := *fetchSetting
	fetchSetting.EnableSSRFProtection = false // network is replaced below, never dialed
	savedClient := httpClient
	previousLimits := providerLimits
	providerLimits = &webRequestLimits{hosts: make(map[string]*webHostState)}
	t.Cleanup(func() { providerLimits = previousLimits })
	t.Cleanup(func() { *fetchSetting = savedFetch; httpClient = savedClient })
}

func TestVideoStorageUsesSingleGETAndPersistsCompleteBody(t *testing.T) {
	configureVideoDownloadTest(t)
	var methods []string
	httpClient = &http.Client{Transport: webpageRenderTransport(func(req *http.Request) (*http.Response, error) {
		methods = append(methods, req.Method)
		return &http.Response{StatusCode: http.StatusOK, ContentLength: 5, Body: io.NopCloser(strings.NewReader("video"))}, nil
	})}

	url, err := StoreVideoFromURL(context.Background(), 50, "upstream-result", "https://media.example/result.mp4", "test")

	require.NoError(t, err)
	assert.Equal(t, []string{http.MethodGet}, methods, "an optional direct HEAD must not consume the download deadline")
	data, err := os.ReadFile(strings.TrimPrefix(url, "/"))
	require.NoError(t, err)
	assert.Equal(t, "video", string(data))
	var asset model.VideoAsset
	require.NoError(t, model.DB.Where("user_id = ? AND task_id = ?", 50, "upstream-result").First(&asset).Error)
	assert.EqualValues(t, 5, asset.Size)
}

func TestVideoStorageProxyRateLimitDoesNotRetryDirect(t *testing.T) {
	configureVideoDownloadTest(t)
	require.NoError(t, model.DB.AutoMigrate(&model.ProxyPoolEvent{}))
	t.Cleanup(func() {
		model.DB.Where("channel_id = ? AND kind = ?", 0, "cooldown_429").Delete(&model.ProxyPoolEvent{})
	})
	var directCalls, proxyCalls int
	httpClient = &http.Client{Transport: webpageRenderTransport(func(req *http.Request) (*http.Response, error) {
		directCalls++
		return nil, errors.New("direct path must not be attempted")
	})}
	const proxyURL = "http://storage-test-proxy.example:8080"
	t.Cleanup(func() { proxy429Cooldown.Delete(proxyURL) })
	proxied, err := GetHttpClientWithProxy(proxyURL)
	require.NoError(t, err)
	savedTransport := proxied.Transport
	t.Cleanup(func() { proxied.Transport = savedTransport })
	proxied.Transport = webpageRenderTransport(func(req *http.Request) (*http.Response, error) {
		proxyCalls++
		return &http.Response{StatusCode: http.StatusTooManyRequests, Header: http.Header{"Retry-After": {"120"}}, Body: io.NopCloser(strings.NewReader("private provider details"))}, nil
	})

	url, err := StoreVideoFromURLForModelWithProxy(context.Background(), 50, "rate-limited", "https://media.example/signed?secret=token", "test", "", proxyURL)

	require.Error(t, err)
	assert.Empty(t, url)
	assert.Equal(t, 1, proxyCalls)
	assert.Zero(t, directCalls)
	var storageErr *VideoStorageError
	require.ErrorAs(t, err, &storageErr)
	assert.Equal(t, http.StatusTooManyRequests, storageErr.StatusCode)
	assert.Contains(t, err.Error(), "rate limits")
	assert.NotContains(t, err.Error(), "secret")
	_, err = StoreVideoFromURL(context.Background(), 50, "another-task", "https://media.example/another.mp4", "test")
	require.ErrorAs(t, err, &storageErr)
	assert.Equal(t, http.StatusTooManyRequests, storageErr.StatusCode)
	assert.Zero(t, directCalls, "the next download must observe the shared cooldown")
}

func TestVideoStorageRejectsPartialOrOverQuotaResult(t *testing.T) {
	for _, tc := range []struct {
		name   string
		length int64
		used   int64
		stage  string
	}{
		{"truncated", 10, 0, "download"},
		{"unknown length crosses remaining quota", -1, VideoMaxQuotaBytes() - 4, "quota"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			configureVideoDownloadTest(t)
			httpClient = &http.Client{Transport: webpageRenderTransport(func(req *http.Request) (*http.Response, error) {
				if tc.used != 0 {
					seedBigVideoAsset(t, 50, "other", "other.mp4", tc.used)
				}
				return &http.Response{StatusCode: http.StatusOK, ContentLength: tc.length, Body: io.NopCloser(strings.NewReader("video"))}, nil
			})}
			url, err := StoreVideoFromURL(t.Context(), 50, "new", "https://media.example/result.mp4", "test")
			assert.Empty(t, url)
			if tc.stage == "quota" {
				assert.ErrorIs(t, err, ErrVideoStorageQuotaExceeded)
			} else {
				var storageErr *VideoStorageError
				require.ErrorAs(t, err, &storageErr)
				assert.Equal(t, tc.stage, storageErr.Stage)
			}
			used, err := model.ActiveVideoStorageBytes(50)
			require.NoError(t, err)
			assert.Equal(t, tc.used, used)
			files, err := filepath.Glob("uploads/videos/50/*")
			require.NoError(t, err)
			assert.Empty(t, files)
		})
	}
}

func TestVideoStorageRejectsOversizedGETBeforeWritingAsset(t *testing.T) {
	configureVideoDownloadTest(t)
	httpClient = &http.Client{Transport: webpageRenderTransport(func(req *http.Request) (*http.Response, error) {
		return &http.Response{StatusCode: http.StatusOK, ContentLength: operation_setting.VideoAssetMaxBytes() + 1, Body: io.NopCloser(strings.NewReader("video"))}, nil
	})}

	url, err := StoreVideoFromURL(context.Background(), 50, "oversized", "https://media.example/result.mp4", "test")

	require.Error(t, err)
	assert.Empty(t, url)
	var count int64
	require.NoError(t, model.DB.Model(&model.VideoAsset{}).Where("user_id = ?", 50).Count(&count).Error)
	assert.Zero(t, count)
	_, statErr := os.Stat("uploads")
	assert.True(t, os.IsNotExist(statErr))
}

func TestVideoStorageTimeoutAndDiskErrorsAreActionableAndRedacted(t *testing.T) {
	for _, tc := range []struct {
		name        string
		downloadErr error
		blockDisk   bool
		stage       string
		message     string
	}{
		{name: "download deadline", downloadErr: context.DeadlineExceeded, stage: "download", message: "download timed out"},
		{name: "upload path unavailable", blockDisk: true, stage: "disk", message: "disk space"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			configureVideoDownloadTest(t)
			if tc.blockDisk {
				require.NoError(t, os.WriteFile("uploads", []byte("fixture"), 0o600))
			}
			httpClient = &http.Client{Transport: webpageRenderTransport(func(req *http.Request) (*http.Response, error) {
				if tc.downloadErr != nil {
					return nil, tc.downloadErr
				}
				return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader("video"))}, nil
			})}
			url, err := StoreVideoFromURL(context.Background(), 50, "failed", "https://media.example/signed?secret=token", "test")
			require.Error(t, err)
			assert.Empty(t, url)
			var storageErr *VideoStorageError
			require.ErrorAs(t, err, &storageErr)
			assert.Equal(t, tc.stage, storageErr.Stage)
			assert.Contains(t, err.Error(), tc.message)
			assert.NotContains(t, err.Error(), "secret")
			if tc.downloadErr != nil {
				assert.ErrorIs(t, err, tc.downloadErr)
			}
		})
	}
}
