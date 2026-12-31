package middleware

import (
	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/service"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestPlaygroundToolsClassifyAgentAndStreamBeforeFirstSelection(t *testing.T) {
	for _, path := range []string{"/pg/chat/completions", "/v1/chat/completions"} {
		t.Run(path, func(t *testing.T) {
			c, _ := gin.CreateTestContext(httptest.NewRecorder())
			c.Request = httptest.NewRequest(http.MethodPost, path, strings.NewReader(`{"model":"agent-model","stream":true,"tools":[{"type":"function","function":{"name":"read_file"}}]}`))
			c.Request.Header.Set("Content-Type", "application/json")
			request, err := getModelFromJSONBody(c)
			require.NoError(t, err)
			require.Equal(t, "agent-model", request.Model)
			require.True(t, common.GetContextKeyBool(c, constant.ContextKeyIsStream))
			opts := (&service.RetryParam{Ctx: c, RequestPath: path}).SelectionOptions()
			require.Equal(t, path == "/pg/chat/completions", opts.IsAgentClient)
			require.Equal(t, path == "/pg/chat/completions", opts.AllowChatToResponses)
			require.True(t, opts.StreamRequest)
			require.False(t, model.IsAgentClientUserAgent(c.Request.UserAgent()))
		})
	}
}
