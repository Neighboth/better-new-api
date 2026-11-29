package controller

import (
	"strconv"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/i18n"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/service/authz"

	"github.com/gin-gonic/gin"
)

// GetUserDetail aggregates everything an administrator may need to know about
// one account in a single request: the profile (without secrets), the recent
// usage logs, the live dashboard sessions, the 2FA state, the OAuth bindings,
// the subscriptions and the ticket count. The route is admin-only and sits
// behind the user:read permission; it exists so the user detail page does not
// fan out into a dozen separate requests.
func GetUserDetail(c *gin.Context) {
	id, err := strconv.Atoi(c.Param("id"))
	if err != nil || id <= 0 {
		common.ApiErrorMsg(c, "invalid user id")
		return
	}
	myRole := c.GetInt("role")
	user, err := model.GetUserById(id, false)
	if err != nil {
		common.ApiError(c, err)
		return
	}
	if !canManageTargetRole(myRole, user.Role) {
		common.ApiErrorI18n(c, i18n.MsgUserNoPermissionSameLevel)
		return
	}
	user.AdminPermissions = authz.Capabilities(user.Id, user.Role)

	now := common.GetTimestamp()

	// Recent usage logs (latest 12). A failure here must not hide the rest
	// of the profile.
	recentLogs, logsTotal, logsErr := model.GetUserLogs(id, 0, 0, 0, "", "", 0, 12, "", "", "")
	if logsErr != nil {
		recentLogs = []*model.Log{}
		logsTotal = 0
	}

	sessions, sessionsErr := model.ListActiveUserSessions(id, "", now)
	if sessionsErr != nil {
		sessions = []model.UserSession{}
	}
	sessionsCount := int64(len(sessions))

	twoFAEnabled, twoFAErr := model.IsTwoFAEnabled(id)
	if twoFAErr != nil {
		twoFAEnabled = false
	}

	bindings, bindingsErr := model.GetUserOAuthBindingsByUserId(id)
	if bindingsErr != nil {
		bindings = nil
	}

	subscriptions, subsErr := model.GetAllUserSubscriptions(id)
	if subsErr != nil {
		subscriptions = []model.SubscriptionSummary{}
	}

	_, ticketsTotal, ticketsErr := model.GetUserTickets(id, 1, 1, "", "")
	if ticketsErr != nil {
		ticketsTotal = 0
	}

	ftJobs, ftErr := model.ListUserFineTuningJobs(id, 100)
	if ftErr != nil {
		ftJobs = []model.FineTuningJob{}
	} else {
		populateFineTuningFileFlags(ftJobs)
	}

	warnings, warningsTotal, warnErr := model.ListUserWarnings(id, 1, 20)
	if warnErr != nil {
		warnings = []*model.UserWarning{}
		warningsTotal = 0
	}

	common.ApiSuccess(c, gin.H{
		"user":                  user,
		"recent_logs":           recentLogs,
		"recent_logs_total":     logsTotal,
		"active_sessions":       sessions,
		"active_sessions_count": sessionsCount,
		"two_fa_enabled":        twoFAEnabled,
		"oauth_bindings":        bindings,
		"subscriptions":         subscriptions,
		"tickets_count":         ticketsTotal,
		"fine_tuning_jobs":      ftJobs,
		"warnings":              warnings,
		"warnings_total":        warningsTotal,
		"server_time":           now,
	})
}

// GetUserDetailLogs returns server-paginated usage logs for a single user on the User Detail page.
func GetUserDetailLogs(c *gin.Context) {
	id, err := strconv.Atoi(c.Param("id"))
	if err != nil || id <= 0 {
		common.ApiErrorMsg(c, "invalid user id")
		return
	}
	myRole := c.GetInt("role")
	user, err := model.GetUserById(id, false)
	if err != nil {
		common.ApiError(c, err)
		return
	}
	if !canManageTargetRole(myRole, user.Role) {
		common.ApiErrorI18n(c, i18n.MsgUserNoPermissionSameLevel)
		return
	}
	pageInfo := common.GetPageQuery(c)
	logType, _ := strconv.Atoi(c.Query("type"))
	modelName := c.Query("model_name")
	logs, total, err := model.GetUserLogs(id, logType, 0, 0, modelName, "", pageInfo.GetStartIdx(), pageInfo.GetPageSize(), "", "", "")
	if err != nil {
		common.ApiError(c, err)
		return
	}
	pageInfo.SetTotal(int(total))
	pageInfo.SetItems(logs)
	common.ApiSuccess(c, pageInfo)
}
