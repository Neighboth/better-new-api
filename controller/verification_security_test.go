package controller

import (
	"bytes"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/i18n"
	"github.com/QuantumNous/new-api/model"
	"github.com/gin-gonic/gin"
	"github.com/glebarez/sqlite"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

func TestRegistrationConsumesCodeBeforeInsertAndCannotReplayAfterDatabaseFailure(t *testing.T) {
	require.NoError(t, i18n.Init())
	oldDB, oldRedis := model.DB, common.RedisEnabled
	oldRegister, oldPassword, oldEmail := common.RegisterEnabled, common.PasswordRegisterEnabled, common.EmailVerificationEnabled
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	require.NoError(t, err)
	sqlDB, err := db.DB()
	require.NoError(t, err)
	t.Cleanup(func() {
		common.DeleteKey("registration-test@example.com", common.EmailVerificationPurpose)
		model.DB, common.RedisEnabled = oldDB, oldRedis
		common.RegisterEnabled, common.PasswordRegisterEnabled, common.EmailVerificationEnabled = oldRegister, oldPassword, oldEmail
		_ = sqlDB.Close()
	})
	model.DB, common.RedisEnabled = db, false
	common.RegisterEnabled, common.PasswordRegisterEnabled, common.EmailVerificationEnabled = true, true, true
	require.NoError(t, db.AutoMigrate(&model.User{}, &model.UserIPActivity{}))
	require.NoError(t, db.Callback().Create().Before("gorm:create").Register("verification:reject_insert", func(tx *gorm.DB) { tx.AddError(fmt.Errorf("synthetic insert failure")) }))
	require.NoError(t, common.RegisterVerificationCodeWithKey("registration-test@example.com", "code01", common.EmailVerificationPurpose))
	engine := gin.New()
	engine.POST("/register", Register)
	body := []byte(`{"username":"synthetic-signup","password":"test-password-123","email":"registration-test@example.com","verification_code":"code01"}`)
	first := httptest.NewRecorder()
	engine.ServeHTTP(first, httptest.NewRequest(http.MethodPost, "/register", bytes.NewReader(body)))
	require.Contains(t, first.Body.String(), "synthetic insert failure")
	second := httptest.NewRecorder()
	engine.ServeHTTP(second, httptest.NewRequest(http.MethodPost, "/register", bytes.NewReader(body)))
	assert.Contains(t, second.Body.String(), i18n.T(nil, i18n.MsgUserVerificationCodeError))
	var count int64
	require.NoError(t, db.Model(&model.User{}).Count(&count).Error)
	assert.Zero(t, count)
}

func TestUnauthenticatedEmailBindDoesNotConsumeVerificationCode(t *testing.T) {
	oldRedis := common.RedisEnabled
	common.RedisEnabled = false
	t.Cleanup(func() {
		common.DeleteKey("bind-test@example.com", common.EmailVerificationPurpose)
		common.RedisEnabled = oldRedis
	})
	require.NoError(t, common.RegisterVerificationCodeWithKey("bind-test@example.com", "code02", common.EmailVerificationPurpose))
	engine := gin.New()
	engine.POST("/bind", EmailBind)
	response := httptest.NewRecorder()
	engine.ServeHTTP(response, httptest.NewRequest(http.MethodPost, "/bind", bytes.NewBufferString(`{"email":"bind-test@example.com","code":"code02"}`)))
	assert.Equal(t, http.StatusUnauthorized, response.Code)
	assert.True(t, common.VerifyCodeWithKey("bind-test@example.com", "code02", common.EmailVerificationPurpose))
}
