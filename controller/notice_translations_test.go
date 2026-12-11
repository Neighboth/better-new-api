package controller

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestNoticeReturnsTranslationsWithoutChangingLegacyData(t *testing.T) {
	common.OptionMapRWMutex.Lock()
	oldOptions := common.OptionMap
	common.OptionMap = map[string]string{"Notice": "Original notice", "NoticeTranslations": `{"tr":{"content":"Türkçe bildirim"}}`}
	common.OptionMapRWMutex.Unlock()
	t.Cleanup(func() {
		common.OptionMapRWMutex.Lock()
		common.OptionMap = oldOptions
		common.OptionMapRWMutex.Unlock()
	})
	response := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(response)
	c.Request = httptest.NewRequest(http.MethodGet, "/api/notice", nil)
	GetNotice(c)
	require.Equal(t, http.StatusOK, response.Code)
	var body struct {
		Success      bool                         `json:"success"`
		Data         string                       `json:"data"`
		Translations map[string]map[string]string `json:"translations"`
	}
	require.NoError(t, common.Unmarshal(response.Body.Bytes(), &body))
	assert.True(t, body.Success)
	assert.Equal(t, "Original notice", body.Data)
	assert.Equal(t, "Türkçe bildirim", body.Translations["tr"]["content"])
}
