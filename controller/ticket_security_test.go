package controller

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/setting/operation_setting"
	"github.com/gin-gonic/gin"
	"github.com/glebarez/sqlite"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

func setupTicketTestEnv(t *testing.T) func() {
	t.Helper()
	gin.SetMode(gin.TestMode)

	origDB := model.DB
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	require.NoError(t, err)
	sqlDB, err := db.DB()
	require.NoError(t, err)
	sqlDB.SetMaxOpenConns(1)
	require.NoError(t, db.AutoMigrate(&model.Ticket{}, &model.TicketMessage{}, &model.User{}))
	model.DB = db

	origTicketSetting := *operation_setting.GetTicketSetting()
	origDomainRestriction := common.EmailDomainRestrictionEnabled
	origDomainWhitelist := append([]string(nil), common.EmailDomainWhitelist...)

	ts := operation_setting.GetTicketSetting()
	ts.Enabled = true
	ts.LiveSupportEnabled = true
	ts.AiAssistantEnabled = false
	ts.NotifyAdminOnNewTicket = false
	ts.NotifyUserOnReply = false

	return func() {
		model.DB = origDB
		*operation_setting.GetTicketSetting() = origTicketSetting
		common.EmailDomainRestrictionEnabled = origDomainRestriction
		common.EmailDomainWhitelist = origDomainWhitelist
	}
}

func TestAdminUpdateTicketPersistsClosedSelection(t *testing.T) {
	defer setupTicketTestEnv(t)()
	require.NoError(t, model.DB.Create(&model.Ticket{Id: 27, UserId: 5, Status: "open", Title: "Payment"}).Error)
	r := gin.New()
	r.PUT("/api/admin/ticket/:id", AdminUpdateTicket)
	w := httptest.NewRecorder()
	r.ServeHTTP(w, httptest.NewRequest(http.MethodPut, "/api/admin/ticket/27", bytes.NewBufferString(`{"status":"closed"}`)))
	require.Equal(t, http.StatusOK, w.Code)
	assert.JSONEq(t, `{"success":true}`, w.Body.String())
	var stored model.Ticket
	require.NoError(t, model.DB.First(&stored, 27).Error)
	assert.Equal(t, model.TicketStatusClosed, stored.Status)
}

func TestLiveSupportDisabledBlocksAPICreation(t *testing.T) {
	cleanup := setupTicketTestEnv(t)
	defer cleanup()

	operation_setting.GetTicketSetting().LiveSupportEnabled = false

	// Guest live support creation must return 403
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request = httptest.NewRequest(http.MethodPost, "/api/ticket/guest", bytes.NewBufferString(`{"contact":"+905551112233","content":"hello"}`))
	c.Request.Header.Set("Content-Type", "application/json")
	CreateGuestTicket(c)
	assert.Equal(t, http.StatusForbidden, w.Code)

	var resp map[string]any
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &resp))
	assert.Equal(t, false, resp["success"])
	assert.Equal(t, "LIVE_SUPPORT_DISABLED", resp["code"])

	// Authenticated live support creation must also return 403
	w2 := httptest.NewRecorder()
	c2, _ := gin.CreateTestContext(w2)
	c2.Set("id", 1)
	c2.Request = httptest.NewRequest(http.MethodPost, "/api/ticket", bytes.NewBufferString(`{"title":"Live Support","content":"hello","live_support":true}`))
	c2.Request.Header.Set("Content-Type", "application/json")
	CreateTicket(c2)
	assert.Equal(t, http.StatusForbidden, w2.Code)
}

func TestGuestLiveSupportEmailWhitelistReturnsI18nCode(t *testing.T) {
	cleanup := setupTicketTestEnv(t)
	defer cleanup()

	common.EmailDomainRestrictionEnabled = true
	common.EmailDomainWhitelist = []string{"gmail.com"}

	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request = httptest.NewRequest(http.MethodPost, "/api/ticket/guest", bytes.NewBufferString(`{"contact":"user@blocked.org","content":"hello"}`))
	c.Request.Header.Set("Content-Type", "application/json")
	CreateGuestTicket(c)

	var resp map[string]any
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &resp))
	assert.Equal(t, false, resp["success"])
	assert.Equal(t, "EMAIL_DOMAIN_WHITELIST_LIVE_SUPPORT", resp["code"])
}

func TestGuestTicketDailyLimitAppliesWithoutActiveSessionLimit(t *testing.T) {
	cleanup := setupTicketTestEnv(t)
	defer cleanup()

	ts := operation_setting.GetTicketSetting()
	ts.GuestDailyCreateLimit = 2
	ts.CreateCooldownSeconds = 0
	resetTicketCreationLimitStoreForTest()

	postGuest := func(ip string) (int, map[string]any) {
		w := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(w)
		c.Request = httptest.NewRequest(http.MethodPost, "/api/ticket/guest", bytes.NewBufferString(`{"contact":"+905551112233","content":"hello"}`))
		c.Request.Header.Set("Content-Type", "application/json")
		c.Request.RemoteAddr = ip + ":12345"
		CreateGuestTicket(c)
		var resp map[string]any
		require.NoError(t, json.Unmarshal(w.Body.Bytes(), &resp))
		return w.Code, resp
	}

	// Both guest sessions succeed despite the first one remaining active.
	_, r1 := postGuest("203.0.113.10")
	require.Equal(t, true, r1["success"])
	_, r2 := postGuest("203.0.113.10")
	require.Equal(t, true, r2["success"])

	_, r3 := postGuest("203.0.113.10")
	assert.Equal(t, false, r3["success"])
	assert.Equal(t, "TICKET_GUEST_DAILY_LIMIT", r3["code"])
}

func TestTicketCreateCooldownIsSharedAcrossGuestAndAuthenticated(t *testing.T) {
	cleanup := setupTicketTestEnv(t)
	defer cleanup()

	ts := operation_setting.GetTicketSetting()
	ts.GuestDailyCreateLimit = 0
	ts.AuthenticatedDailyCreateLimit = 0
	ts.CreateCooldownSeconds = 60
	resetTicketCreationLimitStoreForTest()

	guestRecorder := httptest.NewRecorder()
	guestContext, _ := gin.CreateTestContext(guestRecorder)
	guestContext.Request = httptest.NewRequest(http.MethodPost, "/api/ticket/guest", bytes.NewBufferString(`{"contact":"guest@example.com","content":"hello"}`))
	guestContext.Request.Header.Set("Content-Type", "application/json")
	guestContext.Request.RemoteAddr = "203.0.113.20:12345"
	CreateGuestTicket(guestContext)
	require.Equal(t, http.StatusOK, guestRecorder.Code)
	var guestResponse map[string]any
	require.NoError(t, json.Unmarshal(guestRecorder.Body.Bytes(), &guestResponse))
	require.Equal(t, true, guestResponse["success"])

	userRecorder := httptest.NewRecorder()
	userContext, _ := gin.CreateTestContext(userRecorder)
	userContext.Set("id", 42)
	userContext.Request = httptest.NewRequest(http.MethodPost, "/api/ticket", bytes.NewBufferString(`{"title":"Follow-up","content":"hello"}`))
	userContext.Request.Header.Set("Content-Type", "application/json")
	userContext.Request.RemoteAddr = "203.0.113.20:12345"
	CreateTicket(userContext)

	assert.Equal(t, http.StatusTooManyRequests, userRecorder.Code)
	var resp map[string]any
	require.NoError(t, json.Unmarshal(userRecorder.Body.Bytes(), &resp))
	assert.Equal(t, "TICKET_CREATE_COOLDOWN", resp["code"])
}

func TestAuthenticatedTicketDailyLimitIsPerAccount(t *testing.T) {
	cleanup := setupTicketTestEnv(t)
	defer cleanup()

	ts := operation_setting.GetTicketSetting()
	ts.GuestDailyCreateLimit = 0
	ts.AuthenticatedDailyCreateLimit = 1
	ts.CreateCooldownSeconds = 0
	resetTicketCreationLimitStoreForTest()

	post := func(userID int) map[string]any {
		w := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(w)
		c.Set("id", userID)
		c.Request = httptest.NewRequest(http.MethodPost, "/api/ticket", bytes.NewBufferString(`{"title":"Question","content":"hello"}`))
		c.Request.Header.Set("Content-Type", "application/json")
		c.Request.RemoteAddr = "203.0.113.30:12345"
		CreateTicket(c)
		var response map[string]any
		require.NoError(t, json.Unmarshal(w.Body.Bytes(), &response))
		return response
	}

	first := post(42)
	require.Equal(t, true, first["success"])
	blocked := post(42)
	assert.Equal(t, "TICKET_AUTHENTICATED_DAILY_LIMIT", blocked["code"])
	otherUser := post(43)
	assert.Equal(t, true, otherUser["success"])
}

func TestIsAllowedLiveSupportMedia(t *testing.T) {
	pngHeader := []byte{0x89, 0x50, 0x4E, 0x47, 0x0D, 0x0A, 0x1A, 0x0A, 0x00, 0x00, 0x00, 0x0D}
	mp4Header := []byte{0x00, 0x00, 0x00, 0x18, 'f', 't', 'y', 'p', 'i', 's', 'o', 'm'}
	pdfHeader := []byte("%PDF-1.7\n")
	htmlHeader := []byte("<html><script>alert(1)</script></html>")

	assert.True(t, isAllowedLiveSupportMedia(".png", ".png", pngHeader))
	assert.True(t, isAllowedLiveSupportMedia(".mp4", ".mp4", mp4Header))
	assert.False(t, isAllowedLiveSupportMedia(".pdf", ".pdf", pdfHeader))
	assert.False(t, isAllowedLiveSupportMedia(".zip", ".zip", []byte("PK\x03\x04")))
	assert.False(t, isAllowedLiveSupportMedia(".mp3", ".mp3", []byte("ID3\x03\x00")))
	assert.False(t, isAllowedLiveSupportMedia(".png", ".png", htmlHeader))
}
