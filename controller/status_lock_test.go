package controller

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"testing/synctest"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/setting/console_setting"
	"github.com/QuantumNous/new-api/setting/operation_setting"
	"github.com/gin-gonic/gin"
	"github.com/glebarez/sqlite"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

func TestStatusReleasesExhaustedPoolWaiters(t *testing.T) {
	for _, endpoint := range []struct {
		path   string
		serve  gin.HandlerFunc
		status int
	}{
		{"/api/status", GetStatus, http.StatusOK},
		{"/api/status/test", TestStatus, http.StatusServiceUnavailable},
	} {
		t.Run(endpoint.path, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
				require.NoError(t, err)
				pool, err := db.DB()
				require.NoError(t, err)
				defer pool.Close()
				pool.SetMaxOpenConns(1)
				require.NoError(t, db.AutoMigrate(&model.SubscriptionPlan{}, &model.ByogSetting{}))
				require.NoError(t, db.Create(&model.ByogSetting{Id: 1, Enabled: true}).Error)
				old := model.DB
				model.DB = db
				defer func() { model.DB = old }()
				general := operation_setting.GetGeneralSetting()
				currencies := general.DisplayCurrencies
				general.DisplayCurrencies = nil
				defer func() { general.DisplayCurrencies = currencies }()
				conn, err := pool.Conn(t.Context())
				require.NoError(t, err)
				ctx, cancel := context.WithCancel(t.Context())
				defer cancel()
				r := gin.New()
				r.GET(endpoint.path, endpoint.serve)
				w := httptest.NewRecorder()
				done := make(chan struct{})
				go func() {
					defer close(done)
					r.ServeHTTP(w, httptest.NewRequestWithContext(ctx, http.MethodGet, endpoint.path, nil))
				}()
				synctest.Wait()
				assert.Equal(t, int64(1), pool.Stats().WaitCount)
				cancel()
				synctest.Wait()
				select {
				case <-done:
				default:
					t.Error("disconnected status request still waits for a pooled connection")
				}
				require.NoError(t, conn.Close())
				<-done
				assert.Equal(t, endpoint.status, w.Code)
				if endpoint.path == "/api/status" {
					assert.Contains(t, w.Body.String(), `"byog_enabled":false`)
				}
			})
		})
	}
}

func TestStatusBoundsDatabaseAndRateRequests(t *testing.T) {
	setupConsoleContent(t, common.DatabaseTypeSQLite)
	general := operation_setting.GetGeneralSetting()
	general.DisplayCurrencies = []operation_setting.DisplayCurrencyOption{{Code: "EUR", AutoRate: true, ExchangeRate: 0.9}}
	oldTransport := http.DefaultTransport
	t.Cleanup(func() { http.DefaultTransport = oldTransport })
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	var requests, queries int
	http.DefaultTransport = statusProbeTransport(func(r *http.Request) (*http.Response, error) {
		requests++
		cancel()
		assert.ErrorIs(t, r.Context().Err(), context.Canceled)
		return nil, context.Canceled
	})
	require.NoError(t, model.DB.Callback().Query().Before("gorm:query").Register("test:status_deadlines", func(db *gorm.DB) {
		queries++
		deadline, ok := db.Statement.Context.Deadline()
		assert.True(t, ok && time.Until(deadline) <= 2*time.Second, "unbounded database query")
		assert.ErrorIs(t, db.Statement.Context.Err(), context.Canceled)
	}))
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request = httptest.NewRequestWithContext(ctx, http.MethodGet, "/api/status", nil)
	GetStatus(c)
	assert.Equal(t, 1, requests, "cancellation must stop provider fallback")
	assert.Positive(t, queries)
	assert.Contains(t, w.Body.String(), `"exchange_rate":0.9`)
}

func TestStatusAfterRateTimeoutUsesIndependentDatabaseBudget(t *testing.T) {
	for _, kind := range []common.DatabaseType{common.DatabaseTypeSQLite, common.DatabaseTypeMySQL, common.DatabaseTypePostgreSQL} {
		t.Run(string(kind), func(t *testing.T) {
			setupConsoleContent(t, kind)
			require.NoError(t, model.DB.Create(&model.SubscriptionPlan{Title: "Enabled", Enabled: true}).Error)
			general := operation_setting.GetGeneralSetting()
			general.DisplayCurrencies = []operation_setting.DisplayCurrencyOption{{Code: "EUR", AutoRate: true, ExchangeRate: 0.9}}
			original := http.DefaultTransport
			t.Cleanup(func() { http.DefaultTransport = original })
			var calls int
			http.DefaultTransport = statusProbeTransport(func(r *http.Request) (*http.Response, error) {
				calls++
				deadline, ok := r.Context().Deadline()
				assert.True(t, ok && time.Until(deadline) <= 2*time.Second)
				// Simulate a provider timeout without touching the database or network.
				return nil, context.DeadlineExceeded
			})
			w := httptest.NewRecorder()
			c, _ := gin.CreateTestContext(w)
			c.Request = httptest.NewRequest(http.MethodGet, "/api/status", nil)
			GetStatus(c)
			assert.Positive(t, calls)
			require.Equal(t, http.StatusOK, w.Code)
			var response struct {
				Data struct {
					Subscriptions bool                                      `json:"subscriptions_enabled"`
					Byog          bool                                      `json:"byog_enabled"`
					Currencies    []operation_setting.DisplayCurrencyOption `json:"display_currencies"`
				} `json:"data"`
			}
			require.NoError(t, common.Unmarshal(w.Body.Bytes(), &response))
			assert.True(t, response.Data.Subscriptions)
			assert.True(t, response.Data.Byog)
			require.Len(t, response.Data.Currencies, 1)
			assert.Equal(t, 0.9, response.Data.Currencies[0].ExchangeRate)
		})
	}
}

type statusProbeTransport func(*http.Request) (*http.Response, error)

func (f statusProbeTransport) RoundTrip(request *http.Request) (*http.Response, error) {
	return f(request)
}

type statusProbeWriter struct {
	*httptest.ResponseRecorder
	beforeWrite func()
}

func (w *statusProbeWriter) Write(data []byte) (int, error) {
	w.beforeWrite()
	return w.ResponseRecorder.Write(data)
}

func TestStatusDoesNotBlockConfigurationWritesAtDependencyBoundaries(t *testing.T) {
	for _, boundary := range []string{"exchange-rate request", "database query", "response write"} {
		t.Run(boundary, func(t *testing.T) {
			db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
			require.NoError(t, err)
			sqlDB, err := db.DB()
			require.NoError(t, err)
			t.Cleanup(func() { require.NoError(t, sqlDB.Close()) })
			require.NoError(t, db.AutoMigrate(&model.SubscriptionPlan{}, &model.ByogSetting{}))
			require.NoError(t, db.Create(&model.ByogSetting{Id: 1}).Error)

			oldDB, oldTransport := model.DB, http.DefaultTransport
			model.DB = db
			general := operation_setting.GetGeneralSetting()
			oldGeneral := *general
			general.DisplayCurrencies = nil // no live requests outside the explicit transport fixture
			console := console_setting.GetConsoleSetting()
			oldConsole := *console
			console.FAQEnabled = true
			console.FAQ = `[{"question":"Original question","answer":"Original answer"}]`
			common.OptionMapRWMutex.Lock()
			oldOptions := common.OptionMap
			common.OptionMap = map[string]string{
				"SystemName_tr": "Türkçe site", "Footer_en": "English footer",
				"HomePageContent_tr": "Türkçe ana sayfa", "DocsLink_en": "https://docs.example",
				"PrivacyPolicy_fr": "Politique de confidentialité", "CaptchaFallbackEnabled": "true",
			}
			common.OptionMapRWMutex.Unlock()
			t.Cleanup(func() {
				model.DB, http.DefaultTransport = oldDB, oldTransport
				*general = oldGeneral
				*console = oldConsole
				common.OptionMapRWMutex.Lock()
				common.OptionMap = oldOptions
				common.OptionMapRWMutex.Unlock()
			})

			observed := false
			probe := func() {
				observed = true
				// A slow dependency must not hold the global reader lock: a pending
				// writer otherwise blocks every subsequent option reader too.
				available := common.OptionMapRWMutex.TryLock()
				if available {
					// A concurrent settings change must not alter this response's
					// already captured console content.
					console.FAQ = `[{"question":"Updated question","answer":"Updated answer"}]`
					common.OptionMapRWMutex.Unlock()
				}
				assert.True(t, available, "configuration writes blocked by %s", boundary)
			}
			response := httptest.NewRecorder()
			var writer http.ResponseWriter = response
			switch boundary {
			case "exchange-rate request":
				general.DisplayCurrencies = []operation_setting.DisplayCurrencyOption{{Code: "EUR", AutoRate: true}}
				http.DefaultTransport = statusProbeTransport(func(*http.Request) (*http.Response, error) {
					probe()
					return nil, errors.New("exchange-rate provider unavailable")
				})
			case "database query":
				require.NoError(t, db.Callback().Query().Before("gorm:query").Register("test:status_option_progress", func(*gorm.DB) { probe() }))
			case "response write":
				writer = &statusProbeWriter{ResponseRecorder: response, beforeWrite: probe}
			}
			c, _ := gin.CreateTestContext(writer)
			c.Request = httptest.NewRequest(http.MethodGet, "/api/status?lang=tr", nil)
			GetStatus(c)

			require.True(t, observed, "dependency boundary must be exercised")
			require.Equal(t, http.StatusOK, response.Code)
			var body struct {
				Success bool                   `json:"success"`
				Data    map[string]interface{} `json:"data"`
			}
			require.NoError(t, common.Unmarshal(response.Body.Bytes(), &body))
			assert.True(t, body.Success)
			assert.Equal(t, "Türkçe site", body.Data["system_name"])
			assert.Equal(t, "English footer", body.Data["footer_html"])
			assert.Equal(t, "Türkçe ana sayfa", body.Data["home_page_content"])
			assert.Equal(t, "https://docs.example", body.Data["docs_link"])
			assert.Equal(t, true, body.Data["privacy_policy_enabled"])
			assert.Equal(t, true, body.Data["captcha_fallback"])
			assert.Equal(t, []interface{}{map[string]interface{}{"question": "Original question", "answer": "Original answer"}}, body.Data["faq"])
		})
	}
}
