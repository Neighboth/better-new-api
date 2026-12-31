package controller

import (
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"strings"
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/service/authz"
	"github.com/QuantumNous/new-api/service/mail"

	"github.com/gin-gonic/gin"
	"github.com/glebarez/sqlite"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

func newTestContext(method string, target string, body string) (*gin.Context, *httptest.ResponseRecorder) {
	gin.SetMode(gin.TestMode)
	recorder := httptest.NewRecorder()
	request := httptest.NewRequest(method, target, strings.NewReader(body))
	if body != "" {
		request.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	}
	context, _ := gin.CreateTestContext(recorder)
	context.Request = request
	return context, recorder
}

func TestDirectMailCannotUseBulkFilterOrBypassTargetHierarchy(t *testing.T) {
	db := setupMailRecipientDB(t)
	previousDispatch := dispatchMailCampaign
	var queuedIDs []int
	dispatchMailCampaign = func(id int) { queuedIDs = append(queuedIDs, id) }
	t.Cleanup(func() { dispatchMailCampaign = previousDispatch })
	root := model.User{Id: 10, Username: "mail-root", Role: common.RoleRootUser, Status: common.UserStatusEnabled, AffCode: "mail-root-aff"}
	require.NoError(t, db.Create(&root).Error)
	for _, tc := range []struct {
		name, body string
		role       int
		success    bool
	}{
		{"disabled direct", `{"direct_user_id":2}`, common.RoleRootUser, true},
		{"suspended direct", `{"direct_user_id":3}`, common.RoleRootUser, true},
		{"banned direct", `{"direct_user_id":4}`, common.RoleRootUser, true},
		{"deleted direct", `{"direct_user_id":5}`, common.RoleRootUser, true},
		{"peer target forbidden", `{"direct_user_id":10}`, common.RoleRootUser, false},
		{"missing permission", `{"direct_user_id":2}`, common.RoleCommonUser, false},
		{"cannot widen direct", `{"direct_user_id":2,"all_users":true}`, common.RoleRootUser, false},
		{"cannot add selection", `{"direct_user_id":2,"user_ids":[1]}`, common.RoleRootUser, false},
		{"missing address", `{"direct_user_id":6}`, common.RoleRootUser, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			// Queue only; no SMTP sender or background job is started.
			before := len(queuedIDs)
			body := strings.TrimSuffix(tc.body, "}") + `,"subject":"Hello {username}","content":"Body"}`
			c, response := newTestContext(http.MethodPost, "/api/user/mail/send", body)
			c.Set("id", root.Id)
			c.Set("role", tc.role)
			SendMailCampaign(c)
			var payload struct{ Success bool }
			require.NoError(t, common.Unmarshal(response.Body.Bytes(), &payload))
			assert.Equal(t, tc.success, payload.Success, response.Body.String())
			if !tc.success {
				assert.Len(t, queuedIDs, before)
				return
			}
			require.Len(t, queuedIDs, before+1)
			campaign, err := model.GetMailCampaign(queuedIDs[before])
			require.NoError(t, err)
			assert.Equal(t, "direct", campaign.Audience)
			count, err := mail.IterateCampaignRecipients(campaign, func(batch []model.MailRecipient) error {
				require.Len(t, batch, 1)
				assert.Contains(t, []int{2, 3, 4, 5}, batch[0].Id)
				message := mail.BuildMessage(campaign.Subject, campaign.Content, campaign.IsHtml, campaign.IsPromotional, batch[0])
				assert.Equal(t, "Hello "+batch[0].Username, message.Subject)
				return nil
			})
			require.NoError(t, err)
			assert.Equal(t, 1, count)
		})
	}
}

func TestDirectMailDeliveryRechecksQueuedOperatorTargetAndConsent(t *testing.T) {
	db := setupMailRecipientDB(t)
	actor := model.User{Id: 10, Username: "queued-operator", Role: common.RoleRootUser, Status: common.UserStatusEnabled, AffCode: "queued-operator"}
	require.NoError(t, db.Create(&actor).Error)
	campaign := &model.MailCampaign{Audience: "direct", CreatedBy: actor.Id, UserIds: "2"}
	for _, tc := range []struct {
		name    string
		change  func()
		restore func()
	}{
		{"operator disabled", func() { require.NoError(t, db.Model(&actor).Update("status", common.UserStatusDisabled).Error) }, func() { require.NoError(t, db.Model(&actor).Update("status", common.UserStatusEnabled).Error) }},
		{"target promoted", func() {
			require.NoError(t, db.Model(&model.User{}).Where("id = ?", 2).Update("role", common.RoleRootUser).Error)
		}, func() {
			require.NoError(t, db.Model(&model.User{}).Where("id = ?", 2).Update("role", common.RoleCommonUser).Error)
		}},
		{"malformed direct", func() { campaign.UserIds = "2,3" }, func() { campaign.UserIds = "2" }},
		{"promotional opt out", func() {
			campaign.IsPromotional = true
			require.NoError(t, db.Model(&model.User{}).Where("id = ?", 2).Update("setting", `{"marketing_email_opt_out":true}`).Error)
		}, func() { campaign.IsPromotional = false }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			tc.change()
			defer tc.restore()
			calls := 0
			_, err := mail.IterateCampaignRecipients(campaign, func(batch []model.MailRecipient) error { calls++; return nil })
			require.Error(t, err)
			assert.Zero(t, calls, "authorization must fail before the delivery callback")
		})
	}
}

func TestDirectMailRevokedPermissionBlocksQueuedDeliveryAndNewCampaign(t *testing.T) {
	// The authorization enforcer is process-global. Use an isolated test process
	// so initializing/revoking this fixture cannot replace another test's policy.
	const isolated = "ROUND6_DIRECT_MAIL_AUTHZ_TEST"
	if os.Getenv(isolated) != "1" {
		binary, err := os.Executable()
		require.NoError(t, err)
		command := exec.Command(binary, "-test.run=^TestDirectMailRevokedPermissionBlocksQueuedDeliveryAndNewCampaign$", "-test.timeout=30s")
		command.Env = append(os.Environ(), isolated+"=1")
		output, err := command.CombinedOutput()
		require.NoError(t, err, "%s", output)
		return
	}
	db := setupMailRecipientDB(t)
	require.NoError(t, db.AutoMigrate(&model.CasbinRule{}, &model.AuthzRole{}))
	common.IsMasterNode = false
	require.NoError(t, authz.Init(db))
	actor := model.User{Id: 10, Username: "mail-admin", Role: common.RoleAdminUser, Status: common.UserStatusEnabled, AffCode: "mail-admin"}
	require.NoError(t, db.Create(&actor).Error)
	require.NoError(t, authz.SetUserPermissions(actor.Id, authz.PermissionsMap{"user": {"write": true}}))
	require.True(t, authz.Can(actor.Id, actor.Role, authz.UserWrite))
	queuedID, dispatches := 0, 0
	dispatchMailCampaign = func(id int) { queuedID = id; dispatches++ }
	c, response := newTestContext(http.MethodPost, "/api/user/mail/send", `{"direct_user_id":2,"subject":"Hello","content":"Body"}`)
	c.Set("id", actor.Id)
	c.Set("role", actor.Role)
	SendMailCampaign(c)
	require.Contains(t, response.Body.String(), `"success":true`)
	campaign, err := model.GetMailCampaign(queuedID)
	require.NoError(t, err)
	count, err := mail.IterateCampaignRecipients(campaign, func(batch []model.MailRecipient) error { return nil })
	require.NoError(t, err)
	require.Equal(t, 1, count)

	require.NoError(t, authz.SetUserPermissions(actor.Id, authz.PermissionsMap{"user": {"write": false}}))
	require.False(t, authz.Can(actor.Id, actor.Role, authz.UserWrite))
	deliveries := 0
	_, err = mail.IterateCampaignRecipients(campaign, func(batch []model.MailRecipient) error { deliveries++; return nil })
	require.Error(t, err)
	assert.Zero(t, deliveries, "revoked queued mail must never reach the SMTP boundary")
	c, response = newTestContext(http.MethodPost, "/api/user/mail/send", `{"direct_user_id":2,"subject":"Hello","content":"Body"}`)
	c.Set("id", actor.Id)
	c.Set("role", actor.Role)
	SendMailCampaign(c)
	assert.Contains(t, response.Body.String(), `"success":false`)
	assert.Equal(t, 1, dispatches)
}

// The link of the message has to work without a session: the reader opens it
// from the mailbox and the provider posts the one click request of RFC 8058
// without a cookie. A request without a valid token is refused, the settings of
// a user are not changed by a link that somebody guessed.
func TestUnsubscribeRefusesAnInvalidToken(t *testing.T) {
	context, recorder := newTestContext(http.MethodGet, "/api/user/unsubscribe?token=not-a-token", "")
	Unsubscribe(context)

	assert.Equal(t, http.StatusBadRequest, recorder.Code)
	assert.Contains(t, recorder.Body.String(), "not valid")
}

// A page of the one click POST must not be answered with a page: the provider
// reads the status of the answer.
func TestUnsubscribeAnswersOneClickPostWithoutAPage(t *testing.T) {
	context, recorder := newTestContext(
		http.MethodPost,
		"/api/user/unsubscribe?token=broken",
		"List-Unsubscribe=One-Click",
	)
	Unsubscribe(context)

	assert.Equal(t, http.StatusBadRequest, recorder.Code)
	assert.Contains(t, recorder.Header().Get("Content-Type"), "application/json")
}

func TestUnsubscribeTokenOfAnotherSecretIsRefused(t *testing.T) {
	token := mail.UnsubscribeToken(12)
	require.NotEmpty(t, token)
	context, recorder := newTestContext(http.MethodGet, "/api/user/unsubscribe?token="+token+"-x", "")
	Unsubscribe(context)
	assert.Equal(t, http.StatusBadRequest, recorder.Code)
}

func TestParseIdsIgnoresGarbage(t *testing.T) {
	assert.Equal(t, []int{3, 8}, parseIds("3, 8"))
	assert.Empty(t, parseIds("a,b"))
	assert.Empty(t, parseIds(""))
	assert.Equal(t, []int{7}, normalizeIds([]int{7, 7, 0, -2}))
}

func setupMailRecipientDB(t *testing.T) *gorm.DB {
	t.Helper()
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	require.NoError(t, err)
	require.NoError(t, db.AutoMigrate(&model.User{}, &model.MailCampaign{}))
	sqlDB, err := db.DB()
	require.NoError(t, err)
	sqlDB.SetMaxOpenConns(1)
	previousDB, previousLogDB := model.DB, model.LOG_DB
	model.DB, model.LOG_DB = db, db
	t.Cleanup(func() {
		model.DB, model.LOG_DB = previousDB, previousLogDB
		sqlDB, err := db.DB()
		if err == nil {
			_ = sqlDB.Close()
		}
	})
	users := []model.User{
		{Id: 1, Username: "enabled", Email: "enabled@example.test", Status: common.UserStatusEnabled, Role: common.RoleCommonUser, Group: "default", AffCode: "ctrl-mail-1"},
		{Id: 2, Username: "disabled", Email: "disabled@example.test", Status: common.UserStatusDisabled, Role: common.RoleCommonUser, Group: "default", AffCode: "ctrl-mail-2"},
		{Id: 3, Username: "suspended", Email: "suspended@example.test", Status: common.UserStatusSuspended, Role: common.RoleCommonUser, Group: "default", AffCode: "ctrl-mail-3"},
		{Id: 4, Username: "banned", Email: "banned@example.test", Status: common.UserStatusBanned, Role: common.RoleCommonUser, Group: "default", AffCode: "ctrl-mail-4"},
		{Id: 5, Username: "deleted", Email: "deleted@example.test", Status: common.UserStatusEnabled, Role: common.RoleCommonUser, Group: "default", AffCode: "ctrl-mail-5"},
		{Id: 6, Username: "no-email", Email: "", Status: common.UserStatusEnabled, Role: common.RoleCommonUser, Group: "default", AffCode: "ctrl-mail-6"},
	}
	for index := range users {
		user := &users[index]
		require.NoError(t, db.Create(user).Error)
		if user.Id == 5 {
			require.NoError(t, db.Delete(user).Error)
		}
	}
	return db
}

func TestSearchMailRecipientsReturnsOnlyEnabledAccountsWithEmail(t *testing.T) {
	setupMailRecipientDB(t)

	response := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(response)
	c.Request = httptest.NewRequest(http.MethodGet, "/api/user/mail/recipients?limit=50&page=1", nil)
	SearchMailRecipients(c)

	var payload struct {
		Success bool `json:"success"`
		Data    struct {
			Items []struct {
				Id int `json:"id"`
			} `json:"items"`
		} `json:"data"`
	}
	require.NoError(t, common.Unmarshal(response.Body.Bytes(), &payload))
	require.True(t, payload.Success, response.Body.String())
	require.Len(t, payload.Data.Items, 1)
	assert.Equal(t, 1, payload.Data.Items[0].Id)

	response = httptest.NewRecorder()
	c, _ = gin.CreateTestContext(response)
	c.Request = httptest.NewRequest(http.MethodGet, "/api/user/mail/recipients?ids=1,2,3,4,5,6", nil)
	SearchMailRecipients(c)
	require.NoError(t, common.Unmarshal(response.Body.Bytes(), &payload))
	require.True(t, payload.Success, response.Body.String())
	require.Len(t, payload.Data.Items, 1)
	assert.Equal(t, 1, payload.Data.Items[0].Id)
}

func TestSendMailCampaignRejectsAudiencesMadeOnlyOfExcludedAccounts(t *testing.T) {
	db := setupMailRecipientDB(t)
	require.NoError(t, db.Unscoped().Where("id IN ?", []int{1, 6}).Delete(&model.User{}).Error)

	cases := []struct {
		name string
		body string
	}{
		{
			name: "all users",
			body: `{"subject":"Hello","content":"Body","all_users":true,"user_ids":[2,3,4,5]}`,
		},
		{
			name: "selected users",
			body: `{"subject":"Hello","content":"Body","all_users":false,"user_ids":[2,3,4,5]}`,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			response := httptest.NewRecorder()
			c, _ := gin.CreateTestContext(response)
			c.Request = httptest.NewRequest(http.MethodPost, "/api/user/mail/send", strings.NewReader(tc.body))
			c.Request.Header.Set("Content-Type", "application/json")
			SendMailCampaign(c)

			var payload struct {
				Success bool   `json:"success"`
				Message string `json:"message"`
			}
			require.NoError(t, common.Unmarshal(response.Body.Bytes(), &payload))
			assert.False(t, payload.Success, response.Body.String())
			assert.Contains(t, payload.Message, "No user accepts this message")

			var campaigns int64
			require.NoError(t, model.DB.Model(&model.MailCampaign{}).Count(&campaigns).Error)
			assert.Zero(t, campaigns)
		})
	}
}
