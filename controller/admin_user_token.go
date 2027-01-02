package controller

import (
	"fmt"
	"strconv"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/i18n"
	"github.com/QuantumNous/new-api/model"
	"github.com/gin-gonic/gin"
)

// AdminUserTokenAccess reuses normal token validation under the target account.
// Routes must also require the relevant UserRead/UserWrite permission.
func AdminUserTokenAccess(handler gin.HandlerFunc) gin.HandlerFunc {
	return func(c *gin.Context) {
		userID, err := strconv.Atoi(c.Param("id"))
		if err != nil || userID <= 0 {
			common.ApiErrorI18n(c, i18n.MsgUserInvalidId)
			return
		}
		user, err := model.GetUserById(userID, false)
		if err != nil {
			common.ApiError(c, err)
			return
		}
		if !canManageTargetRole(c.GetInt("role"), user.Role) {
			common.ApiErrorI18n(c, i18n.MsgUserNoPermissionSameLevel)
			return
		}
		actorID := c.GetInt("id")
		original := make(map[string]any, len(c.Keys))
		for key, value := range c.Keys {
			original[key] = value
		}
		params := append(gin.Params(nil), c.Params...)
		defer func() { c.Keys = original; c.Params = params }()
		c.Header("Cache-Control", "private, no-store")
		c.Set("id", userID)
		c.Set("group", user.Group)
		c.Set("role", user.Role)
		c.Set("username", user.Username)
		c.Set(string(constant.ContextKeyUserGroup), user.Group)
		if tokenID := c.Param("token_id"); tokenID != "" {
			for i := range c.Params {
				if c.Params[i].Key == "id" {
					c.Params[i].Value = tokenID
				}
			}
		}
		if c.Request.Method != "GET" {
			model.RecordLog(actorID, model.LogTypeManage, fmt.Sprintf("Admin API key operation: target_user=%d method=%s route=%s", userID, c.Request.Method, c.FullPath()))
		}
		handler(c)
	}
}
