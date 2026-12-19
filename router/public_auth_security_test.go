package router

import (
	"bufio"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/i18n"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/setting/operation_setting"
	"github.com/alicebob/miniredis/v2"
	"github.com/gin-gonic/gin"
	"github.com/glebarez/sqlite"
	"github.com/go-redis/redis/v8"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

type authSiteverifyTransport struct {
	calls  atomic.Int32
	reject bool
}

func (transport *authSiteverifyTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	if req.URL.String() != "https://challenges.cloudflare.com/turnstile/v0/siteverify" {
		return nil, fmt.Errorf("unexpected HTTP request in public-auth fixture")
	}
	transport.calls.Add(1)
	if transport.reject {
		return &http.Response{StatusCode: http.StatusOK, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(`{"success":false}`))}, nil
	}
	return &http.Response{StatusCode: http.StatusOK, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(`{"success":true}`))}, nil
}

func publicAuthRouter(t *testing.T) (*gin.Engine, *miniredis.Miniredis, *authSiteverifyTransport) {
	t.Helper()
	require.NoError(t, i18n.Init())
	previousDB, previousRedis, previousClient := model.DB, common.RedisEnabled, common.RDB
	previousType, previousSite, previousSecret := common.CaptchaType, common.TurnstileSiteKey, common.TurnstileSecretKey
	previousAPI, previousCritical := common.GlobalApiRateLimitEnable, common.CriticalRateLimitEnable
	previousTransport := http.DefaultTransport
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	require.NoError(t, err)
	require.NoError(t, db.AutoMigrate(&model.User{}))
	model.DB = db
	sqlDB, err := db.DB()
	require.NoError(t, err)
	server := miniredis.RunT(t)
	client := redis.NewClient(&redis.Options{Addr: server.Addr()})
	common.RedisEnabled, common.RDB = true, client
	common.CaptchaType, common.TurnstileSiteKey, common.TurnstileSecretKey = common.CaptchaTypeTurnstile, "test-site", "test-secret"
	common.GlobalApiRateLimitEnable, common.CriticalRateLimitEnable = false, false
	transport := &authSiteverifyTransport{}
	http.DefaultTransport = transport
	t.Cleanup(func() {
		_ = client.Close()
		_ = sqlDB.Close()
		model.DB, common.RedisEnabled, common.RDB = previousDB, previousRedis, previousClient
		common.CaptchaType, common.TurnstileSiteKey, common.TurnstileSecretKey = previousType, previousSite, previousSecret
		common.GlobalApiRateLimitEnable, common.CriticalRateLimitEnable = previousAPI, previousCritical
		http.DefaultTransport = previousTransport
	})
	gin.SetMode(gin.TestMode)
	engine := gin.New()
	require.NoError(t, engine.SetTrustedProxies(nil))
	SetApiRouter(engine)
	return engine, server, transport
}

func publicAuthRequest(engine http.Handler, method, path, ip, body string) *httptest.ResponseRecorder {
	request := httptest.NewRequest(method, path, strings.NewReader(body))
	request.RemoteAddr = net.JoinHostPort(ip, "12345")
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set("Accept-Language", "en")
	response := httptest.NewRecorder()
	engine.ServeHTTP(response, request)
	return response
}

func TestPublicAuthRoutesFailClosedWhenRedisIsUnavailable(t *testing.T) {
	engine, _, transport := publicAuthRouter(t)
	common.RDB = nil
	for _, route := range []struct{ method, path string }{
		{http.MethodGet, "/api/verification?email=synthetic@example.com&turnstile=token"},
		{http.MethodPost, "/api/user/register?turnstile=token"},
		{http.MethodGet, "/api/reset_password?email=synthetic@example.com&turnstile=token"},
	} {
		response := publicAuthRequest(engine, route.method, route.path, "192.0.2.1", `{}`)
		assert.Equal(t, http.StatusServiceUnavailable, response.Code, route.path)
	}
	assert.Zero(t, transport.calls.Load(), "store failure must stop before the external CAPTCHA request")
}

func TestPublicAuthLegacyEnabledCaptchaCannotBecomeOffWhenKeysAreMissing(t *testing.T) {
	engine, _, transport := publicAuthRouter(t)
	previousToggle := common.TurnstileCheckEnabled
	common.CaptchaType, common.TurnstileSiteKey, common.TurnstileCheckEnabled = "", "", true
	t.Cleanup(func() { common.TurnstileCheckEnabled = previousToggle })
	var queries atomic.Int32
	require.NoError(t, model.DB.Callback().Query().Before("gorm:query").Register("auth:no_unguarded_query", func(*gorm.DB) { queries.Add(1) }))
	for _, route := range []struct{ method, path string }{
		{http.MethodGet, "/api/verification?email=synthetic@example.com"},
		{http.MethodPost, "/api/user/register"},
	} {
		response := publicAuthRequest(engine, route.method, route.path, "192.0.2.2", `{}`)
		assert.Contains(t, response.Body.String(), i18n.T(nil, i18n.MsgCaptchaTokenRequired))
	}
	assert.Zero(t, transport.calls.Load())
	assert.Zero(t, queries.Load())
}

// Synthetic loopback SMTP only: this fixture delivers nothing outside the test.
func publicAuthSMTP(t *testing.T) *atomic.Int32 {
	t.Helper()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	host, port, err := net.SplitHostPort(listener.Addr().String())
	require.NoError(t, err)
	oldHost, oldPort, oldFrom := common.SMTPServer, common.SMTPPort, common.SMTPFrom
	oldAccount, oldToken := common.SMTPAccount, common.SMTPToken
	oldSSL, oldTLS := common.SMTPSSLEnabled, common.SMTPStartTLSEnabled
	common.SMTPServer, common.SMTPFrom, common.SMTPAccount, common.SMTPToken = host, "sender@example.com", "", ""
	common.SMTPPort, err = strconv.Atoi(port)
	require.NoError(t, err)
	common.SMTPSSLEnabled, common.SMTPStartTLSEnabled = false, false
	var workers sync.WaitGroup
	var messages atomic.Int32
	workers.Add(1)
	go func() {
		defer workers.Done()
		for {
			conn, err := listener.Accept()
			if err != nil {
				return
			}
			workers.Add(1)
			go func() {
				defer workers.Done()
				defer conn.Close()
				_ = conn.SetDeadline(time.Now().Add(5 * time.Second))
				_, _ = fmt.Fprint(conn, "220 loopback ESMTP\r\n")
				reader := bufio.NewReader(conn)
				for {
					line, err := reader.ReadString('\n')
					if err != nil {
						return
					}
					switch {
					case strings.HasPrefix(line, "EHLO"), strings.HasPrefix(line, "HELO"), strings.HasPrefix(line, "MAIL"), strings.HasPrefix(line, "RCPT"):
						_, _ = fmt.Fprint(conn, "250 OK\r\n")
					case strings.HasPrefix(line, "DATA"):
						_, _ = fmt.Fprint(conn, "354 Continue\r\n")
						for {
							line, err = reader.ReadString('\n')
							if err != nil {
								return
							}
							if line == ".\r\n" {
								break
							}
						}
						messages.Add(1)
						_, _ = fmt.Fprint(conn, "250 Accepted\r\n")
					case strings.HasPrefix(line, "QUIT"):
						_, _ = fmt.Fprint(conn, "221 Bye\r\n")
						return
					default:
						return
					}
				}
			}()
		}
	}()
	t.Cleanup(func() {
		_ = listener.Close()
		workers.Wait()
		common.SMTPServer, common.SMTPPort, common.SMTPFrom = oldHost, oldPort, oldFrom
		common.SMTPAccount, common.SMTPToken = oldAccount, oldToken
		common.SMTPSSLEnabled, common.SMTPStartTLSEnabled = oldSSL, oldTLS
	})
	return &messages
}

func TestPublicVerificationCanonicalRecipientBudgetStopsCrossIPGmailAliasSpam(t *testing.T) {
	engine, _, _ := publicAuthRouter(t)
	messages := publicAuthSMTP(t)
	oldDomain, oldAlias := common.EmailDomainRestrictionEnabled, common.EmailAliasRestrictionEnabled
	common.EmailDomainRestrictionEnabled, common.EmailAliasRestrictionEnabled = false, false
	t.Cleanup(func() {
		common.EmailDomainRestrictionEnabled, common.EmailAliasRestrictionEnabled = oldDomain, oldAlias
	})
	first := publicAuthRequest(engine, http.MethodGet, "/api/verification?email="+url.QueryEscape("synthetic.user+one@gmail.com")+"&turnstile=first-token", "192.0.2.3", "")
	require.Contains(t, first.Body.String(), `"success":true`)
	second := publicAuthRequest(engine, http.MethodGet, "/api/verification?email="+url.QueryEscape("syntheticuser+two@googlemail.com")+"&turnstile=second-token", "198.51.100.3", "")
	assert.Equal(t, http.StatusTooManyRequests, second.Code)
	assert.NotEmpty(t, second.Header().Get("Retry-After"))
	assert.Equal(t, int32(1), messages.Load())
}

func TestPublicAuthGlobalBudgetStopsNewIPsBeforeSiteverify(t *testing.T) {
	setting := operation_setting.GetPublicAuthSetting()
	previousEnabled, previousLimit := setting.MailGlobalHourlyEnabled, setting.MailGlobalHourlyLimit
	setting.MailGlobalHourlyEnabled, setting.MailGlobalHourlyLimit = true, 1
	t.Cleanup(func() {
		setting.MailGlobalHourlyEnabled, setting.MailGlobalHourlyLimit = previousEnabled, previousLimit
	})
	engine, _, transport := publicAuthRouter(t)
	publicAuthRequest(engine, http.MethodGet, "/api/verification?email=invalid&turnstile=token-one", "192.0.2.4", "")
	response := publicAuthRequest(engine, http.MethodGet, "/api/verification?email=another@example.com&turnstile=token-two", "198.51.100.4", "")
	assert.Equal(t, http.StatusTooManyRequests, response.Code)
	assert.Equal(t, "3600", response.Header().Get("Retry-After"))
	assert.Equal(t, int32(1), transport.calls.Load())
}

func TestPublicRegistrationBudgetIsAtomicWithoutAsyncIPActivityLogs(t *testing.T) {
	setting := operation_setting.GetPublicAuthSetting()
	previousEnabled, previousLimit := setting.RegisterIPDailyEnabled, setting.RegisterIPDailyLimit
	setting.RegisterIPDailyEnabled, setting.RegisterIPDailyLimit = true, 1
	t.Cleanup(func() {
		setting.RegisterIPDailyEnabled, setting.RegisterIPDailyLimit = previousEnabled, previousLimit
	})
	engine, _, transport := publicAuthRouter(t)
	publicAuthRequest(engine, http.MethodPost, "/api/user/register?turnstile=token-one", "192.0.2.5", `{}`)
	response := publicAuthRequest(engine, http.MethodPost, "/api/user/register?turnstile=token-two", "192.0.2.5", `{}`)
	assert.Equal(t, http.StatusTooManyRequests, response.Code)
	assert.Equal(t, "86400", response.Header().Get("Retry-After"))
	assert.Equal(t, int32(1), transport.calls.Load())
}

func TestPublicAuthRejectedCaptchaCannotSendMailOrInsertAUser(t *testing.T) {
	engine, _, transport := publicAuthRouter(t)
	transport.reject = true
	messages := publicAuthSMTP(t)
	var queries atomic.Int32
	require.NoError(t, model.DB.Callback().Query().Before("gorm:query").Register("public_auth:reject_before_query", func(*gorm.DB) { queries.Add(1) }))
	for _, route := range []struct{ method, path, body string }{
		{http.MethodGet, "/api/verification?email=synthetic@example.com&turnstile=rejected-mail-token", ""},
		{http.MethodGet, "/api/reset_password?email=synthetic@example.com&turnstile=rejected-reset-token", ""},
		{http.MethodPost, "/api/user/register?turnstile=rejected-register-token", `{"username":"synthetic-signup","password":"test-password-123","email":"synthetic@example.com","verification_code":"abc123"}`},
	} {
		response := publicAuthRequest(engine, route.method, route.path, "192.0.2.44", route.body)
		assert.Contains(t, response.Body.String(), `"success":false`)
	}
	assert.Zero(t, messages.Load())
	assert.Zero(t, queries.Load(), "CAPTCHA failure must precede the database and the handler")
}

func TestPublicVerificationReplayCannotSendToAnotherRecipient(t *testing.T) {
	engine, _, _ := publicAuthRouter(t)
	messages := publicAuthSMTP(t)
	oldDomain, oldAlias := common.EmailDomainRestrictionEnabled, common.EmailAliasRestrictionEnabled
	common.EmailDomainRestrictionEnabled, common.EmailAliasRestrictionEnabled = false, false
	t.Cleanup(func() {
		common.EmailDomainRestrictionEnabled, common.EmailAliasRestrictionEnabled = oldDomain, oldAlias
	})
	first := publicAuthRequest(engine, http.MethodGet, "/api/verification?email=synthetic@example.com&turnstile=replayed-token", "192.0.2.46", "")
	require.Contains(t, first.Body.String(), `"success":true`)
	second := publicAuthRequest(engine, http.MethodGet, "/api/verification?email=other@example.com&turnstile=replayed-token", "198.51.100.46", "")
	assert.Contains(t, second.Body.String(), `"success":false`)
	assert.Equal(t, int32(1), messages.Load())
}

func TestPublicVerificationAndResetShareRecipientBudgetAndHonorExpiry(t *testing.T) {
	engine, server, _ := publicAuthRouter(t)
	messages := publicAuthSMTP(t)
	require.NoError(t, model.DB.Create(&model.User{Username: "synthetic-reset", Email: "reset-test@example.com"}).Error)
	first := publicAuthRequest(engine, http.MethodGet, "/api/reset_password?email=reset-test@example.com&turnstile=reset-token-one", "192.0.2.60", "")
	require.Contains(t, first.Body.String(), `"success":true`)
	server.FastForward(31 * time.Second)
	second := publicAuthRequest(engine, http.MethodGet, "/api/verification?email=reset-test@example.com&turnstile=verify-token-two", "198.51.100.60", "")
	assert.Equal(t, http.StatusTooManyRequests, second.Code)
	assert.Equal(t, "29", second.Header().Get("Retry-After"))
	server.FastForward(29 * time.Second)
	third := publicAuthRequest(engine, http.MethodGet, "/api/reset_password?email=reset-test@example.com&turnstile=reset-token-three", "203.0.113.60", "")
	assert.Contains(t, third.Body.String(), `"success":true`)
	assert.Equal(t, int32(2), messages.Load())
}

func TestPublicAuthClosedRedisCannotUseMemoryFallback(t *testing.T) {
	engine, server, transport := publicAuthRouter(t)
	server.Close()
	response := publicAuthRequest(engine, http.MethodPost, "/api/user/register?turnstile=closed-store", "192.0.2.70", `{}`)
	assert.Equal(t, http.StatusServiceUnavailable, response.Code)
	assert.Zero(t, transport.calls.Load())
}
