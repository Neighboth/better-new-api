package controller

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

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
