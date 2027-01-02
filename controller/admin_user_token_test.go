package controller

import (
	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"net/http"
	"net/http/httptest"
	"strconv"
	"testing"
)

func TestAdminUserTokenAccessEnforcesTargetOwnerAndRestoresActor(t *testing.T) {
	db := setupTokenControllerTestDB(t)
	require.NoError(t, db.AutoMigrate(&model.User{}, &model.Log{}))
	user := model.User{Username: "target", AffCode: "target", Role: common.RoleCommonUser, Group: "default", Status: common.UserStatusEnabled}
	other := model.User{Username: "other", AffCode: "other", Role: common.RoleCommonUser}
	require.NoError(t, db.Create(&user).Error)
	require.NoError(t, db.Create(&other).Error)
	token := seedToken(t, db, user.Id, "owned", "private-key-fixture")
	foreign := seedToken(t, db, other.Id, "foreign", "another-private-key")
	for _, tc := range []struct {
		tokenID int
		success bool
	}{{token.Id, true}, {foreign.Id, false}} {
		w := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(w)
		c.Set("id", 999)
		c.Set("role", common.RoleRootUser)
		c.Params = gin.Params{{Key: "id", Value: strconv.Itoa(user.Id)}, {Key: "token_id", Value: strconv.Itoa(tc.tokenID)}}
		c.Request = httptest.NewRequest(http.MethodGet, "/tokens", nil)
		AdminUserTokenAccess(GetTokenKey)(c)
		var result struct {
			Success bool `json:"success"`
		}
		require.NoError(t, common.Unmarshal(w.Body.Bytes(), &result))
		assert.Equal(t, tc.success, result.Success, w.Body.String())
		assert.Equal(t, 999, c.GetInt("id"))
		assert.Equal(t, common.RoleRootUser, c.GetInt("role"))
		assert.Equal(t, strconv.Itoa(user.Id), c.Param("id"))
		assert.Equal(t, "private, no-store", w.Header().Get("Cache-Control"))
		if tc.success {
			assert.Contains(t, w.Body.String(), "private-key-fixture")
		} else {
			assert.NotContains(t, w.Body.String(), "another-private-key")
		}
	}
}
