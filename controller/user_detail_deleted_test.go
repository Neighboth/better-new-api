package controller

import (
	"net/http"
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

func TestAdminCanHardDeleteArchivedUserButCannotHardDeleteRoot(t *testing.T) {
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	require.NoError(t, err)
	require.NoError(t, db.AutoMigrate(
		&model.User{}, &model.Token{}, &model.TwoFA{}, &model.TwoFABackupCode{},
		&model.PasskeyCredential{}, &model.UserOAuthBinding{}, &model.UserSession{},
		&model.AuthFlow{}, &model.ExternalIdentityClaim{}, &model.Log{},
	))
	previousDB, previousLogDB, previousRedis := model.DB, model.LOG_DB, common.RedisEnabled
	model.DB, model.LOG_DB, common.RedisEnabled = db, db, false
	t.Cleanup(func() {
		model.DB, model.LOG_DB, common.RedisEnabled = previousDB, previousLogDB, previousRedis
		sqlDB, err := db.DB()
		require.NoError(t, err)
		require.NoError(t, sqlDB.Close())
	})

	archived := model.User{Username: "archived-hard-delete", Email: "archived@example.test", Role: common.RoleCommonUser, Group: "default"}
	require.NoError(t, db.Create(&archived).Error)
	require.NoError(t, db.Delete(&archived).Error)

	response := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(response)
	c.Request = httptest.NewRequest(http.MethodDelete, "/api/user/1", nil)
	c.Params = gin.Params{{Key: "id", Value: strconv.Itoa(archived.Id)}}
	c.Set("role", common.RoleAdminUser)
	DeleteUser(c)
	assert.Equal(t, http.StatusOK, response.Code, response.Body.String())
	var payload struct {
		Success bool `json:"success"`
	}
	require.NoError(t, common.Unmarshal(response.Body.Bytes(), &payload))
	assert.True(t, payload.Success, response.Body.String())
	var remaining int64
	require.NoError(t, db.Unscoped().Model(&model.User{}).Where("id = ?", archived.Id).Count(&remaining).Error)
	assert.Zero(t, remaining, "archived account must be permanently removed")

	root := model.User{Username: "archived-root", Role: common.RoleRootUser, Group: "default", AffCode: "archived-root-aff"}
	require.NoError(t, db.Create(&root).Error)
	require.NoError(t, db.Delete(&root).Error)
	response = httptest.NewRecorder()
	c, _ = gin.CreateTestContext(response)
	c.Request = httptest.NewRequest(http.MethodDelete, "/api/user/1", nil)
	c.Params = gin.Params{{Key: "id", Value: strconv.Itoa(root.Id)}}
	c.Set("role", common.RoleAdminUser)
	DeleteUser(c)
	require.NoError(t, common.Unmarshal(response.Body.Bytes(), &payload))
	assert.False(t, payload.Success, response.Body.String())
	require.NoError(t, db.Unscoped().Model(&model.User{}).Where("id = ?", root.Id).Count(&remaining).Error)
	assert.EqualValues(t, 1, remaining, "root account must remain archived")
}
