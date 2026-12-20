package controller

import (
	"net/http/httptest"
	"strconv"
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	"github.com/gin-gonic/gin"
	"github.com/glebarez/sqlite"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

func TestDeletedUserDetailShowsMailHistory(t *testing.T) {
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	require.NoError(t, err)
	require.NoError(t, db.AutoMigrate(&model.User{}, &model.UserIPActivity{}, &model.Log{}))
	previousDB, previousLogDB, previousRedis := model.DB, model.LOG_DB, common.RedisEnabled
	model.DB, model.LOG_DB, common.RedisEnabled = db, db, false
	t.Cleanup(func() { model.DB, model.LOG_DB, common.RedisEnabled = previousDB, previousLogDB, previousRedis })
	sqlDB, err := db.DB()
	require.NoError(t, err)
	sqlDB.SetMaxOpenConns(1)

	user := model.User{Username: "deleted-mail-profile", Email: "deleted-mail@example.test", Role: common.RoleCommonUser, Group: "default"}
	require.NoError(t, db.Create(&user).Error)
	model.RecordMailDelivery(common.MailDeliveryEvent{
		Kind:       "verification",
		Recipient:  user.Email,
		UserID:     user.Id,
		IP:         "203.0.113.77",
		Success:    true,
		ErrorClass: "",
	})
	require.NoError(t, db.Delete(&user).Error)

	response := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(response)
	c.Request = httptest.NewRequest("GET", "/api/user/1/detail", nil)
	c.Params = gin.Params{{Key: "id", Value: strconv.Itoa(user.Id)}}
	c.Set("role", common.RoleRootUser)
	GetUserDetail(c)

	body := response.Body.String()
	assert.Contains(t, body, "Mail verification to deleted-mail@example.test: sent")
	assert.Contains(t, body, `"type":8`)
	assert.Contains(t, body, `"ip":"203.0.113.77"`)
}
