/*
Copyright (C) 2023-2026 QuantumNous

This program is free software: you can redistribute it and/or modify
it under the terms of the GNU Affero General Public License as
published by the Free Software Foundation, either version 3 of the
License, or (at your option) any later version.

This program is distributed in the hope that it will be useful,
but WITHOUT ANY WARRANTY; without even the implied warranty of
MERCHANTABILITY or FITNESS FOR A PARTICULAR PURPOSE. See the
GNU Affero General Public License for more details.

You should have received a copy of the GNU Affero General Public License
along with this program. If not, see <https://www.gnu.org/licenses/>.

For commercial licensing, please contact support@quantumnous.com
*/

package controller

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/service"
	"github.com/QuantumNous/new-api/setting/system_setting"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func postBlogAPITester(c *gin.Context, body string) *httptest.ResponseRecorder {
	recorder := httptest.NewRecorder()
	ctx, _ := gin.CreateTestContext(recorder)
	ctx.Request = httptest.NewRequest(http.MethodPost, "/api/blog/api-tester", strings.NewReader(body))
	ctx.Request.Header.Set("Content-Type", "text/plain")
	BlogAPITester(ctx)
	return recorder
}

func TestBlogAPITesterAnswersCorsPreflight(t *testing.T) {
	recorder := httptest.NewRecorder()
	ctx, _ := gin.CreateTestContext(recorder)
	ctx.Request = httptest.NewRequest(http.MethodOptions, "/api/blog/api-tester", nil)
	BlogAPITesterOptions(ctx)
	assert.Equal(t, http.StatusNoContent, recorder.Code)
	assert.Equal(t, "*", recorder.Header().Get("Access-Control-Allow-Origin"))
	assert.Contains(t, recorder.Header().Get("Access-Control-Allow-Methods"), "POST")
	assert.Contains(t, recorder.Header().Get("Access-Control-Allow-Headers"), "Content-Type")
}

func TestBlogAPITesterRejectsPrivateTargetsAndUnsafeRequests(t *testing.T) {
	setting := system_setting.GetFetchSetting()
	previous := *setting
	t.Cleanup(func() { *setting = previous })
	setting.EnableSSRFProtection = true

	for _, body := range []string{
		`{"url":"http://127.0.0.1/status"}`,
		`{"url":"http://169.254.169.254/latest/meta-data"}`,
		`{"url":"file:///etc/passwd"}`,
		`{"url":"https://user:pass@example.com/"}`,
	} {
		recorder := postBlogAPITester(nil, body)
		assert.Equal(t, http.StatusBadRequest, recorder.Code, body)
		assert.NotContains(t, recorder.Body.String(), "passwd")
	}

	recorder := postBlogAPITester(nil, `{"url":"https://example.com/","method":"CONNECT"}`)
	assert.Equal(t, http.StatusBadRequest, recorder.Code)
	assert.Contains(t, recorder.Body.String(), "method is not allowed")
	recorder = postBlogAPITester(nil, `{"url":"https://example.com/","headers":{"Cookie":"session=1"}}`)
	assert.Equal(t, http.StatusBadRequest, recorder.Code)
	assert.Contains(t, recorder.Body.String(), "not allowed")
	recorder = postBlogAPITester(nil, `{"url":"https://example.com/","method":"GET","body":"x"}`)
	assert.Equal(t, http.StatusBadRequest, recorder.Code)
}

func TestBlogAPITesterProxiesRequestAndReturnsUpstreamStatus(t *testing.T) {
	setting := system_setting.GetFetchSetting()
	previous := *setting
	t.Cleanup(func() { *setting = previous })
	setting.EnableSSRFProtection = false
	service.InitHttpClient()

	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/limited" {
			w.Header().Set("Retry-After", "7")
			w.WriteHeader(http.StatusTooManyRequests)
			_, _ = w.Write([]byte(`{"error":"slow down"}`))
			return
		}
		if r.Header.Get("Authorization") != "Bearer secret-token" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		if r.Header.Get("X-Client-Name") != "My App" {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		body := make([]byte, 64)
		n, _ := r.Body.Read(body)
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusCreated)
		_, _ = w.Write([]byte(`{"method":"` + r.Method + `","body":` + string(body[:n]) + `}`))
	}))
	defer upstream.Close()

	payload, err := common.Marshal(gin.H{
		"url":    upstream.URL + "/echo",
		"method": "POST",
		"headers": gin.H{
			"Authorization": "Bearer secret-token",
			"X-Client-Name": "My App",
			"Content-Type":  "application/json",
		},
		"body": `{"hello":"world"}`,
	})
	require.NoError(t, err)
	recorder := postBlogAPITester(nil, string(payload))
	require.Equal(t, http.StatusOK, recorder.Code, recorder.Body.String())
	assert.Equal(t, "*", recorder.Header().Get("Access-Control-Allow-Origin"))
	var response struct {
		Success bool `json:"success"`
		Data    struct {
			Status  int               `json:"status"`
			Headers map[string]string `json:"headers"`
			Body    string            `json:"body"`
		} `json:"data"`
	}
	require.NoError(t, common.Unmarshal(recorder.Body.Bytes(), &response))
	assert.True(t, response.Success)
	assert.Equal(t, http.StatusCreated, response.Data.Status)
	assert.Equal(t, "application/json", response.Data.Headers["content-type"])
	assert.Contains(t, response.Data.Body, `"method":"POST"`)
	assert.Contains(t, response.Data.Body, `"hello":"world"`)
	require.NotContains(t, recorder.Body.String(), "Bearer secret-token")

	limitedPayload, err := common.Marshal(gin.H{"url": upstream.URL + "/limited"})
	require.NoError(t, err)
	limited := postBlogAPITester(nil, string(limitedPayload))
	require.Equal(t, http.StatusOK, limited.Code)
	var limitedResponse struct {
		Data struct {
			Status  int               `json:"status"`
			Headers map[string]string `json:"headers"`
		} `json:"data"`
	}
	require.NoError(t, common.Unmarshal(limited.Body.Bytes(), &limitedResponse))
	assert.Equal(t, http.StatusTooManyRequests, limitedResponse.Data.Status)
	assert.Equal(t, "7", limitedResponse.Data.Headers["retry-after"])
}
