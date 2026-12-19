package controller

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	"github.com/gin-gonic/gin"
	"github.com/glebarez/sqlite"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

func TestClearSelfUserBindingUsesAuthenticatedUserAndClearsDiscord(t *testing.T) {
	previousDB, previousRedis := model.DB, common.RedisEnabled
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	require.NoError(t, err)
	require.NoError(t, db.AutoMigrate(&model.User{}))
	model.DB = db
	common.RedisEnabled = false
	t.Cleanup(func() {
		model.DB = previousDB
		common.RedisEnabled = previousRedis
	})
	user := &model.User{
		Username: "self-unbind-user", Password: "password-hash", DiscordId: "discord-991", DiscordUsername: "alice#991", AffCode: "self-unbind-code",
		Role: common.RoleCommonUser, Status: common.UserStatusEnabled, Group: "default",
	}
	other := &model.User{
		Username: "other-unbind-user", Password: "password-hash", DiscordId: "discord-992", AffCode: "other-unbind-code",
		Role: common.RoleCommonUser, Status: common.UserStatusEnabled, Group: "default",
	}
	require.NoError(t, db.Create(user).Error)
	require.NoError(t, db.Create(other).Error)

	gin.SetMode(gin.TestMode)
	recorder := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(recorder)
	c.Request = httptest.NewRequest(http.MethodDelete, "/api/user/bindings/discord", nil)
	c.Params = gin.Params{{Key: "binding_type", Value: "discord"}}
	c.Set("id", user.Id)
	ClearSelfUserBinding(c)

	assert.Equal(t, http.StatusOK, recorder.Code)
	var updatedSelf, unchangedOther model.User
	require.NoError(t, db.First(&updatedSelf, user.Id).Error)
	require.NoError(t, db.First(&unchangedOther, other.Id).Error)
	assert.Empty(t, updatedSelf.DiscordId)
	assert.Empty(t, updatedSelf.DiscordUsername)
	assert.Equal(t, "discord-992", unchangedOther.DiscordId)
}

func TestClearSelfUserBindingRejectsMissingIdentityAndUnsupportedTypes(t *testing.T) {
	for _, test := range []struct {
		name        string
		userID      int
		bindingType string
	}{
		{name: "missing authenticated user", bindingType: "discord"},
		{name: "unsupported binding", userID: 42, bindingType: "custom"},
	} {
		t.Run(test.name, func(t *testing.T) {
			w := httptest.NewRecorder()
			c, _ := gin.CreateTestContext(w)
			c.Request = httptest.NewRequest(http.MethodDelete, "/api/user/bindings/"+test.bindingType, nil)
			c.Params = gin.Params{{Key: "binding_type", Value: test.bindingType}}
			if test.userID > 0 {
				c.Set("id", test.userID)
			}
			ClearSelfUserBinding(c)
			var response struct {
				Success bool `json:"success"`
			}
			require.NoError(t, common.Unmarshal(w.Body.Bytes(), &response))
			assert.False(t, response.Success)
		})
	}
}
