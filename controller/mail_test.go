package controller

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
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
