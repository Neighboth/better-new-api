package controller

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/setting/system_setting"
	"github.com/gin-gonic/gin"
	"github.com/glebarez/sqlite"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

// The bundler can inject its own favicon link on top of the one in the
// template; browsers honor the last rel=icon, so RenderIndexPage must rewrite
// every occurrence - otherwise the default icon wins over the site's.
func TestReplaceAllLinkHrefsRewritesEveryIconLink(t *testing.T) {
	page := `<head>` +
		`<link rel="icon" type="image/png" href="/logo.png" />` +
		`<link rel="stylesheet" href="/app.css" />` +
		`<link rel="icon" href="/favicon.ico">` +
		`</head>`

	got := replaceAllLinkHrefs(page, `rel="icon"`, "https://cdn.example.com/icon.png")

	assert.Equal(t, 2, strings.Count(got, "https://cdn.example.com/icon.png"))
	assert.NotContains(t, got, "/favicon.ico")
	assert.NotContains(t, got, `href="/logo.png"`)
	assert.Contains(t, got, `href="/app.css"`)
	// Idempotent: running it again changes nothing further.
	assert.Equal(t, got, replaceAllLinkHrefs(got, `rel="icon"`, "https://cdn.example.com/icon.png"))
}

func testSeoIndexPage() []byte {
	return []byte(`<!doctype html><html lang="en"><head>` +
		`<title>New API</title>` +
		`<meta name="title" content="New API" />` +
		`<meta name="description" content="Default description" />` +
		`</head><body></body></html>`)
}

func TestLanguagePreferencesShareOneCanonicalURL(t *testing.T) {
	for _, lang := range []string{"en", "tr", "zh_CN", "zh_TW"} {
		page := string(renderIndexPageForLocale(testSeoIndexPage(), lang, "https://example.com", "/pricing", true))
		assert.Contains(t, page, `<link rel="canonical" href="https://example.com/pricing" />`)
		assert.NotContains(t, page, `?lang=`)
		assert.NotContains(t, page, `hreflang=`)
		assert.Contains(t, page, `<html lang="`+seoLocaleForLanguage(lang).hreflang+`">`)
	}
}

func TestRenderBlogPostIndexPageReplacesMetadataWithoutDuplicates(t *testing.T) {
	page := string(renderBlogPostIndexPage(
		testSeoIndexPage(),
		"tr",
		"https://example.com",
		"/blog/42",
		false,
		"Başlık & <Test>",
		"Açıklama & <özet>",
		"https://cdn.example.com/cover.png",
	))
	assert.Contains(t, page, `<html lang="tr">`)
	assert.Contains(t, page, `<title>Başlık &amp; &lt;Test&gt;</title>`)
	assert.Equal(t, 1, strings.Count(page, `<meta name="description"`))
	assert.Equal(t, 1, strings.Count(page, `<meta property="og:title"`))
	assert.Contains(t, page, `content="Başlık &amp; &lt;Test&gt;"`)
	assert.Contains(t, page, `content="Açıklama &amp; &lt;özet&gt;"`)
	assert.Contains(t, page, `content="https://cdn.example.com/cover.png"`)
	assert.Contains(t, page, `<meta property="og:type" content="article" />`)
	assert.Contains(t, page, `<link rel="canonical" href="https://example.com/blog/42" />`)
}

func TestSitemapListsEachCanonicalPageOnceWithoutLanguageVariants(t *testing.T) {
	previousDB := model.DB
	previousAddress := system_setting.ServerAddress
	common.OptionMapRWMutex.Lock()
	previousOptionMap := common.OptionMap
	if common.OptionMap == nil {
		common.OptionMap = make(map[string]string)
	}
	previousBlogEnabled, hadBlogEnabled := common.OptionMap["BlogEnabled"]
	common.OptionMap["BlogEnabled"] = "true"
	common.OptionMapRWMutex.Unlock()
	t.Cleanup(func() {
		model.DB = previousDB
		system_setting.ServerAddress = previousAddress
		common.OptionMapRWMutex.Lock()
		if common.OptionMap != nil {
			if hadBlogEnabled {
				common.OptionMap["BlogEnabled"] = previousBlogEnabled
			} else {
				delete(common.OptionMap, "BlogEnabled")
			}
		}
		if previousOptionMap == nil {
			common.OptionMap = nil
		}
		common.OptionMapRWMutex.Unlock()
	})

	db, err := gorm.Open(sqlite.Open("file:"+strings.ReplaceAll(t.Name(), "/", "_")+"?mode=memory&cache=shared"), &gorm.Config{})
	require.NoError(t, err)
	require.NoError(t, db.AutoMigrate(&model.BlogPost{}))
	model.DB = db
	system_setting.ServerAddress = "https://example.com"

	updated := time.Date(2026, 12, 24, 10, 0, 0, 0, time.UTC)
	post := model.BlogPost{Title: "Release", Content: "Body", Published: true}
	require.NoError(t, db.Create(&post).Error)
	require.NoError(t, db.Model(&post).UpdateColumn("updated_at", updated).Error)

	recorder := httptest.NewRecorder()
	ctx, _ := gin.CreateTestContext(recorder)
	ctx.Request = httptest.NewRequest(http.MethodGet, "/sitemap.xml", nil)
	GetSitemapXML(ctx)
	require.Equal(t, http.StatusOK, recorder.Code)
	body := recorder.Body.String()
	postURL := fmt.Sprintf("https://example.com/blog/%d", post.Id)
	assert.Equal(t, "application/xml; charset=utf-8", recorder.Header().Get("Content-Type"))
	assert.NotContains(t, body, "xml-stylesheet")
	assert.NotContains(t, body, "http://www.w3.org/1999/xhtml")
	assert.Contains(t, body, "<loc>"+postURL+"</loc>")
	assert.Contains(t, body, "<lastmod>2026-12-24</lastmod>")
	assert.NotContains(t, body, "?lang=")
	assert.Equal(t, 1, strings.Count(body, "<loc>"+postURL+"</loc>"))
}
