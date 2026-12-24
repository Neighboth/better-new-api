package controller

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/setting/operation_setting"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestRequestEpayReturnsSuccessPayloadForConfiguredMethod(t *testing.T) {
	initModelListColumnNames(t)
	db := setupManageUserTestDB(t)
	require.NoError(t, db.AutoMigrate(&model.TopUp{}))

	origPayMethods := operation_setting.PayMethods
	origPayAddress := operation_setting.PayAddress
	origEpayID := operation_setting.EpayId
	origEpayKey := operation_setting.EpayKey
	origMinTopUp := operation_setting.MinTopUp
	origPrice := operation_setting.Price
	origQuotaPerUnit := common.QuotaPerUnit
	origDisplayType := operation_setting.GetGeneralSetting().QuotaDisplayType
	origOptionMap := map[string]string{}
	common.OptionMapRWMutex.Lock()
	if common.OptionMap == nil {
		common.OptionMap = make(map[string]string)
	}
	for _, key := range []string{"EpayProviders", "ServerAddress"} {
		origOptionMap[key] = common.OptionMap[key]
	}
	common.OptionMapRWMutex.Unlock()
	t.Cleanup(func() {
		operation_setting.PayMethods = origPayMethods
		operation_setting.PayAddress = origPayAddress
		operation_setting.EpayId = origEpayID
		operation_setting.EpayKey = origEpayKey
		operation_setting.MinTopUp = origMinTopUp
		operation_setting.Price = origPrice
		common.QuotaPerUnit = origQuotaPerUnit
		operation_setting.GetGeneralSetting().QuotaDisplayType = origDisplayType
		common.OptionMapRWMutex.Lock()
		for key, value := range origOptionMap {
			common.OptionMap[key] = value
		}
		common.OptionMapRWMutex.Unlock()
	})

	operation_setting.PayMethods = []map[string]string{
		{"name": "Alipay", "type": " Alipay "},
	}
	operation_setting.PayAddress = "https://pay.example.com"
	operation_setting.EpayId = "1001"
	operation_setting.EpayKey = "secret"
	operation_setting.MinTopUp = 1
	operation_setting.Price = 1
	common.QuotaPerUnit = 500000
	operation_setting.GetGeneralSetting().QuotaDisplayType = operation_setting.QuotaDisplayTypeUSD
	common.OptionMapRWMutex.Lock()
	common.OptionMap["EpayProviders"] = ""
	common.OptionMap["ServerAddress"] = "https://api.example.com"
	common.OptionMapRWMutex.Unlock()

	user := model.User{
		Username: "epay-user", Password: "password", Role: common.RoleCommonUser,
		Status: common.UserStatusEnabled, Group: "default", AffCode: "epay-aff",
	}
	require.NoError(t, db.Create(&user).Error)

	gin.SetMode(gin.TestMode)
	recorder := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(recorder)
	c.Request = httptest.NewRequest(http.MethodPost, "/api/user/pay", strings.NewReader(`{"amount":10,"payment_method":"ALIPAY"}`))
	c.Request.Header.Set("Content-Type", "application/json")
	c.Set("id", user.Id)

	RequestEpay(c)

	require.Equal(t, http.StatusOK, recorder.Code)
	assert.Contains(t, recorder.Body.String(), `"success":true`)
	assert.Contains(t, recorder.Body.String(), `"message":"success"`)
	assert.Contains(t, recorder.Body.String(), `"url":"https://pay.example.com/submit.php"`)
	var stored model.TopUp
	require.NoError(t, db.Where("user_id = ?", user.Id).First(&stored).Error)
	assert.Equal(t, "ALIPAY", stored.PaymentMethod)
}
