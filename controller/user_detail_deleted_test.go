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

func TestAdminCanReadDeletedUserProfileWithoutExposingSecrets(t *testing.T) {
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	require.NoError(t, err)
	require.NoError(t, db.AutoMigrate(&model.User{}, &model.UserIPActivity{}))
	previousDB, previousLogDB := model.DB, model.LOG_DB
	model.DB, model.LOG_DB = db, db
	t.Cleanup(func() { model.DB, model.LOG_DB = previousDB, previousLogDB })
	user := model.User{Username: "deleted-profile", Email: "deleted@example.test", Password: "must-not-leak", Role: common.RoleCommonUser, Group: "default"}
	require.NoError(t, db.Create(&user).Error)
	require.NoError(t, db.Create(&model.UserIPActivity{UserId: user.Id, IP: "203.0.113.42", Action: "login", FirstSeenAt: 100, LastSeenAt: 200}).Error)
	require.NoError(t, db.Delete(&user).Error)
	_, err = model.GetUserById(user.Id, false)
	require.Error(t, err, "normal authentication lookups must still exclude deleted users")
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request = httptest.NewRequest("GET", "/api/user/1/detail", nil)
	c.Params = gin.Params{{Key: "id", Value: strconv.Itoa(user.Id)}}
	c.Set("role", common.RoleRootUser)
	GetUserDetail(c)
	assert.Contains(t, w.Body.String(), "deleted@example.test")
	assert.Contains(t, w.Body.String(), `"last_known_ip":"203.0.113.42"`)
	assert.NotContains(t, w.Body.String(), "must-not-leak")
}
