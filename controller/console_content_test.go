package controller

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/setting/console_setting"
	"github.com/QuantumNous/new-api/setting/operation_setting"
	"github.com/gin-gonic/gin"
	"github.com/glebarez/sqlite"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/driver/mysql"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	"gorm.io/gorm/schema"
)

// External DSNs must refer to disposable databases. Each run gets its own tables.
func setupConsoleContent(t *testing.T, kind common.DatabaseType) {
	t.Helper()
	var driver gorm.Dialector = sqlite.Open(":memory:")
	if kind != common.DatabaseTypeSQLite {
		key := "TEST_" + strings.ToUpper(string(kind)) + "_DSN"
		dsn := os.Getenv(key)
		if dsn == "" {
			t.Skip(key + " not configured")
		}
		if kind == common.DatabaseTypeMySQL {
			driver = mysql.Open(dsn)
		} else {
			driver = postgres.Open(dsn)
		}
	}
	mainKind, logKind := common.MainDatabaseType(), common.LogDatabaseType()
	common.SetDatabaseTypes(kind, kind)
	t.Cleanup(func() { common.SetDatabaseTypes(mainKind, logKind) })
	db, err := gorm.Open(driver, &gorm.Config{NamingStrategy: schema.NamingStrategy{
		TablePrefix: "content_" + strings.ToLower(common.GetRandomString(10)) + "_",
	}})
	require.NoError(t, err)
	pool, err := db.DB()
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, pool.Close()) })
	tables := []any{&model.Option{}, &model.Log{}, &model.User{}, &model.SubscriptionPlan{}, &model.ByogSetting{}}
	require.NoError(t, db.AutoMigrate(tables...))
	t.Cleanup(func() { require.NoError(t, db.Migrator().DropTable(tables...)) })
	require.NoError(t, db.Create(&model.ByogSetting{Id: 1}).Error)
	withOptionMap(t, map[string]string{})
	oldDB, oldLog, oldRedis := model.DB, model.LOG_DB, common.RedisEnabled
	model.DB, model.LOG_DB, common.RedisEnabled = db, db, false
	general := operation_setting.GetGeneralSetting()
	oldCurrencies := general.DisplayCurrencies
	general.DisplayCurrencies = nil
	console := console_setting.GetConsoleSetting()
	oldConsole := *console
	console.FAQEnabled, console.ApiInfoEnabled, console.AnnouncementsEnabled = true, true, true
	console.ModelTagsBoxEnabled = false
	t.Cleanup(func() {
		model.DB, model.LOG_DB, common.RedisEnabled = oldDB, oldLog, oldRedis
		general.DisplayCurrencies = oldCurrencies
		*console = oldConsole
	})
}

func TestConsoleContentModelTagDescriptionsSurviveBulkSave(t *testing.T) {
	setupConsoleContent(t, common.DatabaseTypeSQLite)
	config := `{"builtin_descriptions_i18n":{":nitro":{"tr":"Hızlı yanıt"}},"custom_tags":[{"tag":":fast","descriptions_i18n":{"fr":"Rapide"}}]}`
	body, err := common.Marshal(gin.H{"options": gin.H{
		"console_setting.model_tags_box_enabled": true,
		"console_setting.model_tags_config":      config,
	}})
	require.NoError(t, err)
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request = httptest.NewRequest(http.MethodPut, "/api/option/bulk", bytes.NewReader(body))
	UpdateOptionsBulk(c)
	require.JSONEq(t, `{"success":true,"message":""}`, w.Body.String())
	var row model.Option
	require.NoError(t, model.DB.First(&row, &model.Option{Key: "console_setting.model_tags_config"}).Error)
	assert.JSONEq(t, config, row.Value)
	w = httptest.NewRecorder()
	c, _ = gin.CreateTestContext(w)
	c.Request = httptest.NewRequest(http.MethodGet, "/api/status?lang=ja", nil)
	GetStatus(c)
	var response struct {
		Data map[string]any `json:"data"`
	}
	require.NoError(t, common.Unmarshal(w.Body.Bytes(), &response))
	assert.Equal(t, true, response.Data["model_tags_box_enabled"])
	assert.Equal(t, config, response.Data["model_tags_config"])
}

func TestConsoleContentRoundTrip(t *testing.T) {
	for _, kind := range []common.DatabaseType{common.DatabaseTypeSQLite, common.DatabaseTypeMySQL, common.DatabaseTypePostgreSQL} {
		t.Run(string(kind), func(t *testing.T) {
			setupConsoleContent(t, kind)
			router := gin.New()
			router.PUT("/api/option/", UpdateOption)
			router.PUT("/api/option/bulk", UpdateOptionsBulk)
			router.GET("/api/status", GetStatus)
			router.GET("/api/notice", GetNotice)
			request := func(method, path string, input any, success bool) gin.H {
				t.Helper()
				data, err := common.Marshal(input)
				require.NoError(t, err)
				w := httptest.NewRecorder()
				router.ServeHTTP(w, httptest.NewRequest(method, path, bytes.NewReader(data)))
				require.Equal(t, http.StatusOK, w.Code)
				var result gin.H
				require.NoError(t, common.Unmarshal(w.Body.Bytes(), &result))
				require.Equal(t, success, result["success"], result["message"])
				return result
			}
			faq := `[{"id":1,"question":"Question","answer":"Answer","translations":{"vi":{"question":"Câu hỏi"},"zh-TW":{"answer":"回答"}}}]`
			api := `[{"id":2,"url":"https://api.example/v1","route":"Route","description":"Info","color":"blue","translations":{"ja":{"route":"経路"},"fr":{"description":"Détails"}}}]`
			older := `{"id":3,"content":"News","publishDate":"2026-12-08T12:00:00Z","translations":{"zh":{"content":"公告"},"ru":{"extra":"Подробности"}}}`
			latest := `{"content":"Update","publishDate":"2026-12-14T00:00:00Z","translations":{"tr":{"content":"Güncelleme"}}}`
			notice := `{"tr":{"content":"Duyuru"},"en":{"content":"News 🎉"},"fr":{"content":"Avis"},"ru":{"content":"Новости"},"ja":{"content":"お知らせ"},"vi":{"content":"Thông báo"},"zh":{"content":"简体"},"zh-TW":{"content":"繁體"}}`
			items := map[string]string{"faq": faq, "api_info": api, "announcements": "[" + older + "," + latest + "]"}
			for key, raw := range items {
				request(http.MethodPut, "/api/option/", gin.H{"key": "console_setting." + key, "value": raw}, true)
			}
			request(http.MethodPut, "/api/option/bulk", gin.H{"options": gin.H{"Notice": "Original", "NoticeTranslations": notice}}, true)
			request(http.MethodPut, "/api/option/bulk", gin.H{"options": gin.H{"Notice": "Rejected", "NoticeTranslations": `{"tr":{"content":9}}`}}, false)
			request(http.MethodPut, "/api/option/", gin.H{"key": "console_setting.api_info", "value": strings.Replace(api, `"route":"経路"`, `"url":"https://other.example"`, 1)}, false)
			rows, err := model.AllOption()
			require.NoError(t, err)
			stored := map[string]string{}
			for _, row := range rows {
				stored[row.Key] = row.Value
			}
			assert.Equal(t, "Original", stored["Notice"])
			assert.JSONEq(t, notice, stored["NoticeTranslations"])
			for key, raw := range items {
				assert.JSONEq(t, raw, stored["console_setting."+key])
			}
			response := request(http.MethodGet, "/api/notice", nil, true)
			assert.Equal(t, "Original", response["data"])
			actual, err := common.Marshal(response["translations"])
			require.NoError(t, err)
			assert.JSONEq(t, notice, string(actual))
			status := request(http.MethodGet, "/api/status?lang=tr", nil, true)["data"].(map[string]any)
			// The notification center consumes the first 20 entries in display order.
			items["announcements"] = "[" + latest + "," + older + "]"
			for key, raw := range items {
				actual, err := common.Marshal(status[key])
				require.NoError(t, err)
				assert.JSONEq(t, raw, string(actual), key)
			}
		})
	}
}
