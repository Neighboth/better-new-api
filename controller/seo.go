package controller

import (
	"encoding/base64"
	"fmt"
	"html"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/pkg/icon"
	"github.com/QuantumNous/new-api/setting/system_setting"

	"github.com/gin-gonic/gin"
)

// Well-known AI training crawlers, toggled through the robots policy option.
var aiCrawlerAgents = []string{
	"GPTBot",
	"OAI-SearchBot",
	"ChatGPT-User",
	"ClaudeBot",
	"Claude-User",
	"anthropic-ai",
	"Google-Extended",
	"CCBot",
	"PerplexityBot",
	"Bytespider",
	"Amazonbot",
	"cohere-ai",
	"Meta-ExternalAgent",
	"Applebot-Extended",
}

func seoOption(key string) string {
	common.OptionMapRWMutex.RLock()
	defer common.OptionMapRWMutex.RUnlock()
	return strings.TrimSpace(common.OptionMap[key])
}

func siteBaseURL(c *gin.Context) string {
	if base := strings.TrimRight(system_setting.ServerAddress, "/"); base != "" {
		return base
	}
	scheme := "https"
	if c.Request.TLS == nil {
		scheme = "http"
	}
	return scheme + "://" + c.Request.Host
}

type seoLocale struct {
	interfaceLang string
	hreflang      string
	queryCode     string
}

// supportedSEOLocales is the single source of truth for the eight interface
// languages. hreflang values must be valid BCP-47 tags, while queryCode is the
// language selector value accepted by the server and browser i18n detector.
var supportedSEOLocales = []seoLocale{
	{interfaceLang: "en", hreflang: "en", queryCode: "en"},
	{interfaceLang: "tr", hreflang: "tr", queryCode: "tr"},
	{interfaceLang: "zh_CN", hreflang: "zh-CN", queryCode: "zh_CN"},
	{interfaceLang: "zh_TW", hreflang: "zh-TW", queryCode: "zh_TW"},
	{interfaceLang: "ja", hreflang: "ja", queryCode: "ja"},
	{interfaceLang: "fr", hreflang: "fr", queryCode: "fr"},
	{interfaceLang: "ru", hreflang: "ru", queryCode: "ru"},
	{interfaceLang: "vi", hreflang: "vi", queryCode: "vi"},
}

func seoLocaleForLanguage(lang string) seoLocale {
	normalized := normalizeLang(lang)
	for _, locale := range supportedSEOLocales {
		if locale.interfaceLang == normalized {
			return locale
		}
	}
	return supportedSEOLocales[0]
}

func seoPageURL(baseURL, currentPath string) string {
	base := strings.TrimRight(strings.TrimSpace(baseURL), "/")
	path := strings.TrimSpace(currentPath)
	if path == "" {
		path = "/"
	}
	if !strings.HasPrefix(path, "/") {
		path = "/" + path
	}
	if base == "" {
		return path
	}
	return base + path
}

func withLanguageQuery(targetURL, queryCode string) string {
	sep := "?"
	if strings.Contains(targetURL, "?") {
		sep = "&"
	}
	return targetURL + sep + "lang=" + queryCode
}

func seoAlternateLinks(baseURL, currentPath, lang string, explicitLang bool) string {
	locale := seoLocaleForLanguage(lang)
	target := seoPageURL(baseURL, currentPath)
	canonical := target
	if explicitLang {
		canonical = withLanguageQuery(target, locale.queryCode)
	}
	var b strings.Builder
	b.WriteString(`    <link rel="canonical" href="` + html.EscapeString(canonical) + `" />` + "\n")
	for _, alternate := range supportedSEOLocales {
		href := withLanguageQuery(target, alternate.queryCode)
		b.WriteString(fmt.Sprintf(`    <link rel="alternate" hreflang="%s" href="%s" />`+"\n", alternate.hreflang, html.EscapeString(href)))
	}
	b.WriteString(`    <link rel="alternate" hreflang="x-default" href="` + html.EscapeString(target) + `" />` + "\n")
	return b.String()
}

// BuildRobotsTxt renders robots.txt from the configured policy:
// allow_all / block_all / block_ai / block_ai_training / custom.
func BuildRobotsTxt(c *gin.Context) {
	var b strings.Builder
	policy := seoOption("RobotsPolicy")
	customRules := seoOption("RobotsCustomRules")

	writeGroup := func(agent string, allow bool) {
		b.WriteString("User-agent: " + agent + "\n")
		if allow {
			b.WriteString("Allow: /\n\n")
		} else {
			b.WriteString("Disallow: /\n\n")
		}
	}

	switch policy {
	case "block_all":
		writeGroup("*", false)
	case "block_ai":
		writeGroup("*", true)
		for _, agent := range aiCrawlerAgents {
			writeGroup(agent, false)
		}
	case "custom":
		if customRules != "" {
			b.WriteString(customRules)
			if !strings.HasSuffix(customRules, "\n") {
				b.WriteString("\n")
			}
			b.WriteString("\n")
		} else {
			writeGroup("*", true)
		}
	default: // allow_all
		writeGroup("*", true)
	}

	if policy != "block_all" {
		b.WriteString("Sitemap: " + siteBaseURL(c) + "/sitemap.xml\n")
	}

	c.Header("Content-Type", "text/plain; charset=utf-8")
	c.String(http.StatusOK, b.String())
}

func serveLLMSText(c *gin.Context, optionKey string) {
	content := seoOption(optionKey)
	if content == "" {
		c.Status(http.StatusNotFound)
		return
	}
	c.Header("Content-Type", "text/plain; charset=utf-8")
	c.String(http.StatusOK, content)
}

func GetLLMSTxt(c *gin.Context) {
	serveLLMSText(c, "LLMSTxt")
}

func GetLLMSFullTxt(c *gin.Context) {
	serveLLMSText(c, "LLMSFullTxt")
}

// GetSitemapXML lists the public pages plus every published blog post and any
// custom URLs the administrator added, complete with multi-language xhtml:link alternates.
func GetSitemapXML(c *gin.Context) {
	base := siteBaseURL(c)
	var b strings.Builder
	b.WriteString(`<?xml version="1.0" encoding="UTF-8"?>` + "\n")
	b.WriteString(`<?xml-stylesheet type="text/xsl" href="/sitemap.xsl"?>` + "\n")
	b.WriteString(`<urlset xmlns="http://www.sitemaps.org/schemas/sitemap/0.9" xmlns:xhtml="http://www.w3.org/1999/xhtml">` + "\n")

	seenURLs := make(map[string]bool)
	writeURL := func(loc string, lastmod string, priority string, isMultilingual bool) {
		if seenURLs[loc] {
			return
		}
		seenURLs[loc] = true
		b.WriteString("  <url>\n")
		b.WriteString("    <loc>" + html.EscapeString(loc) + "</loc>\n")
		if isMultilingual {
			sep := "?"
			if strings.Contains(loc, "?") {
				sep = "&"
			}
			for _, sl := range supportedSEOLocales {
				href := loc + sep + "lang=" + sl.queryCode
				b.WriteString(fmt.Sprintf(`    <xhtml:link rel="alternate" hreflang="%s" href="%s"/>`+"\n", sl.hreflang, html.EscapeString(href)))
			}
			b.WriteString(fmt.Sprintf(`    <xhtml:link rel="alternate" hreflang="x-default" href="%s"/>`+"\n", html.EscapeString(loc)))
		}
		if lastmod != "" {
			b.WriteString("    <lastmod>" + lastmod + "</lastmod>\n")
		}
		b.WriteString("    <priority>" + priority + "</priority>\n")
		b.WriteString("  </url>\n")
	}

	writeURL(base+"/", "", "1.0", true)
	for _, path := range []string{"/pricing", "/about", "/docs", "/rankings", "/sign-up", "/sign-in"} {
		writeURL(base+path, "", "0.6", true)
	}

	if seoOption("BlogEnabled") == "true" {
		writeURL(base+"/blog", "", "0.8", true)
		if posts, err := model.ListPublishedBlogPostsForSitemap(); err == nil {
			for _, post := range posts {
				writeURL(base+fmt.Sprintf("/blog/%d", post.Id), post.UpdatedAt.UTC().Format(time.DateOnly), "0.7", true)
			}
		}
	}

	for _, raw := range strings.Split(seoOption("SitemapCustomUrls"), "\n") {
		raw = strings.TrimSpace(raw)
		if raw == "" {
			continue
		}
		if strings.HasPrefix(raw, "/") {
			raw = base + raw
		}
		if !strings.HasPrefix(raw, "http://") && !strings.HasPrefix(raw, "https://") {
			continue
		}
		writeURL(raw, "", "0.5", false)
	}

	b.WriteString("</urlset>\n")
	c.Header("Content-Type", "application/xml; charset=utf-8")
	c.String(http.StatusOK, b.String())
}

// An XHTML alternate-link namespace disables Chromium's native XML tree view.
// Serialize the XML as readable markup without changing the crawler payload.
func GetSitemapStylesheet(c *gin.Context) {
	c.Data(http.StatusOK, "application/xslt+xml; charset=utf-8", []byte(`<?xml version="1.0" encoding="UTF-8"?>
<xsl:stylesheet version="1.0" xmlns:xsl="http://www.w3.org/1999/XSL/Transform">
<xsl:output method="html" encoding="UTF-8"/>
<xsl:template match="/"><html><head><title>Sitemap XML</title><style>body{margin:24px}pre{white-space:pre-wrap;overflow-wrap:anywhere;font:13px/1.6 monospace}</style></head><body><pre><xsl:text>&lt;?xml version="1.0" encoding="UTF-8"?&gt;&#10;</xsl:text><xsl:apply-templates mode="xml"/></pre></body></html></xsl:template>
<xsl:template match="*" mode="xml"><xsl:text>&lt;</xsl:text><xsl:value-of select="name()"/><xsl:if test="not(parent::*)"><xsl:for-each select="namespace::*[name() != 'xml']"><xsl:text> xmlns</xsl:text><xsl:if test="name() != ''"><xsl:text>:</xsl:text><xsl:value-of select="name()"/></xsl:if><xsl:text>="</xsl:text><xsl:value-of select="."/><xsl:text>"</xsl:text></xsl:for-each></xsl:if><xsl:for-each select="@*"><xsl:text> </xsl:text><xsl:value-of select="name()"/><xsl:text>="</xsl:text><xsl:value-of select="."/><xsl:text>"</xsl:text></xsl:for-each><xsl:choose><xsl:when test="node()"><xsl:text>&gt;</xsl:text><xsl:apply-templates mode="xml"/><xsl:text>&lt;/</xsl:text><xsl:value-of select="name()"/><xsl:text>&gt;</xsl:text></xsl:when><xsl:otherwise><xsl:text>/&gt;</xsl:text></xsl:otherwise></xsl:choose></xsl:template>
<xsl:template match="text()" mode="xml"><xsl:value-of select="."/></xsl:template>
<xsl:template match="processing-instruction()" mode="xml"/>
</xsl:stylesheet>`))
}

// RenderIndexPage injects the configured SEO metadata into the SPA shell so
// crawlers see the site name, icon and description in the first HTML response
// instead of the build-time defaults.
func RenderIndexPage(indexPage []byte) []byte {
	siteName := common.SystemName
	if siteName == "" {
		siteName = "New API"
	}
	prefix := seoOption("SEOTitlePrefix")
	title := siteName
	if prefix != "" {
		title = siteName + " - " + prefix
	}
	description := seoOption("SEODescription")
	keywords := seoOption("SEOKeywords")
	socialImage := seoOption("SEOSocialImage")
	icon := getEffectiveFaviconURL("")
	return RenderCustomIndexPage(indexPage, siteName, title, description, keywords, icon, socialImage)
}

func RenderCustomIndexPage(indexPage []byte, siteName, title, description, keywords, icon, socialImage string) []byte {
	page := string(indexPage)

	// Title + meta title/description.
	page = replaceTagContent(page, "<title>", "</title>", html.EscapeString(title))
	page = replaceMeta(page, `name="title"`, html.EscapeString(title))
	if description != "" {
		page = replaceMeta(page, `name="description"`, html.EscapeString(description))
	}

	// Favicon and icon links.
	page = updateFaviconLinks(page, icon)

	// Dynamic Google Analytics
	gaID := strings.TrimSpace(common.OptionMap["GoogleAnalyticsId"])
	var gaInject strings.Builder
	if gaID != "" {
		gaInject.WriteString(fmt.Sprintf("<script async src=\"https://www.googletagmanager.com/gtag/js?id=%s\"></script>\n", html.EscapeString(gaID)))
		gaInject.WriteString("<script>\nwindow.dataLayer = window.dataLayer || [];\nfunction gtag(){dataLayer.push(arguments);}\ngtag('js', new Date());\ngtag('config', '" + html.EscapeString(gaID) + "');\n</script>\n")
	}
	page = strings.ReplaceAll(page, "<!--Google Analytics-->", gaInject.String())

	// Dynamic Umami
	umamiSiteID := strings.TrimSpace(common.OptionMap["UmamiWebsiteId"])
	umamiScriptURL := strings.TrimSpace(common.OptionMap["UmamiScriptUrl"])
	if umamiScriptURL == "" {
		umamiScriptURL = "https://analytics.umami.is/script.js"
	}
	var umamiInject strings.Builder
	if umamiSiteID != "" {
		umamiInject.WriteString(fmt.Sprintf("<script defer src=\"%s\" data-website-id=\"%s\"></script>\n", html.EscapeString(umamiScriptURL), html.EscapeString(umamiSiteID)))
	}
	page = strings.ReplaceAll(page, "<!--umami-->", umamiInject.String())

	// Dynamic Microsoft Clarity
	clarityID := strings.TrimSpace(common.OptionMap["ClarityProjectId"])
	var clarityInject strings.Builder
	if clarityID != "" {
		clarityInject.WriteString(fmt.Sprintf("<script type=\"text/javascript\">\n(function(c,l,a,r,i,t,y){\nc[a]=c[a]||function(){(c[a].q=c[a].q||[]).push(arguments)};\nt=l.createElement(r);t.async=1;t.src=\"https://www.clarity.ms/tag/\"+i;\ny=l.getElementsByTagName(r)[0];y.parentNode.insertBefore(t,y);\n})(window, document, \"clarity\", \"script\", \"%s\");\n</script>\n", html.EscapeString(clarityID)))
	}
	page = strings.ReplaceAll(page, "<!--clarity-->", clarityInject.String())

	// Extra tags go right before </head>.
	var extra strings.Builder
	if clarityID != "" && !strings.Contains(page, clarityID) {
		extra.WriteString(clarityInject.String() + "\n    ")
	}
	if icon != "" {
		extra.WriteString(`<link rel="shortcut icon" href="` + html.EscapeString(icon) + `" />` + "\n    ")
		extra.WriteString(`<link rel="apple-touch-icon" href="` + html.EscapeString(icon) + `" />` + "\n    ")
	}

	// Schema.org WebSite JSON-LD structured data for Google Search Logo & Site Name
	serverAddr := strings.TrimSpace(common.OptionMap["ServerAddress"])
	if serverAddr == "" {
		serverAddr = "/"
	}
	logoUrl := icon
	if strings.HasPrefix(logoUrl, "/") && serverAddr != "/" {
		logoUrl = strings.TrimSuffix(serverAddr, "/") + logoUrl
	}
	jsonLd := fmt.Sprintf(`{"@context":"https://schema.org","@type":"WebSite","name":%q,"url":%q,"image":%q}`, siteName, serverAddr, logoUrl)
	extra.WriteString(`<script type="application/ld+json">` + jsonLd + `</script>` + "\n    ")

	if keywords != "" {
		extra.WriteString(`<meta name="keywords" content="` + html.EscapeString(keywords) + `" />` + "\n    ")
	}
	extra.WriteString(`<meta property="og:type" content="website" />` + "\n    ")
	extra.WriteString(`<meta property="og:site_name" content="` + html.EscapeString(siteName) + `" />` + "\n    ")
	extra.WriteString(`<meta property="og:title" content="` + html.EscapeString(title) + `" />` + "\n    ")
	if description != "" {
		extra.WriteString(`<meta property="og:description" content="` + html.EscapeString(description) + `" />` + "\n    ")
	}
	if socialImage != "" {
		extra.WriteString(`<meta property="og:image" content="` + html.EscapeString(socialImage) + `" />` + "\n    ")
		extra.WriteString(`<meta name="twitter:card" content="summary_large_image" />` + "\n    ")
		extra.WriteString(`<meta name="twitter:image" content="` + html.EscapeString(socialImage) + `" />` + "\n    ")
	} else if icon != "" {
		extra.WriteString(`<meta property="og:image" content="` + html.EscapeString(icon) + `" />` + "\n    ")
		extra.WriteString(`<meta name="twitter:card" content="summary" />` + "\n    ")
		extra.WriteString(`<meta name="twitter:image" content="` + html.EscapeString(icon) + `" />` + "\n    ")
	} else {
		extra.WriteString(`<meta name="twitter:card" content="summary" />` + "\n    ")
	}
	extra.WriteString(`<meta name="twitter:title" content="` + html.EscapeString(title) + `" />` + "\n    ")
	if description != "" {
		extra.WriteString(`<meta name="twitter:description" content="` + html.EscapeString(description) + `" />` + "\n    ")
	}

	idx := strings.Index(page, "</head>")
	if idx >= 0 {
		page = page[:idx] + "    " + extra.String() + page[idx:]
	}
	return []byte(page)
}

func replaceTagContent(page, open, close, content string) string {
	start := strings.Index(page, open)
	if start < 0 {
		return page
	}
	start += len(open)
	end := strings.Index(page[start:], close)
	if end < 0 {
		return page
	}
	return page[:start] + content + page[start+end:]
}

func replaceMeta(page, attr, content string) string {
	re := regexp.MustCompile(`(?is)<meta\s+[^>]*?` + regexp.QuoteMeta(attr) + `[^>]*?>`)
	match := re.FindStringIndex(page)
	if match == nil {
		return page
	}
	tag := page[match[0]:match[1]]
	contentRe := regexp.MustCompile(`(?s)content="[^"]*"`)
	if !contentRe.MatchString(tag) {
		return page
	}
	newTag := contentRe.ReplaceAllString(tag, fmt.Sprintf(`content="%s"`, content))
	return page[:match[0]] + newTag + page[match[1]:]
}

func replaceLinkHref(page, attr, href string) string {
	needle := "<link " + attr
	idx := strings.Index(page, needle)
	if idx < 0 {
		return page
	}
	hrefIdx := strings.Index(page[idx:], `href="`)
	if hrefIdx < 0 {
		return page
	}
	hrefStart := idx + hrefIdx + len(`href="`)
	hrefEnd := strings.Index(page[hrefStart:], `"`)
	if hrefEnd < 0 {
		return page
	}
	return page[:hrefStart] + href + page[hrefStart+hrefEnd:]
}

// replaceAllLinkHrefs applies replaceLinkHref to every matching link tag.
func replaceAllLinkHrefs(page, attr, href string) string {
	needle := "<link " + attr
	var out strings.Builder
	rest := page
	for {
		idx := strings.Index(rest, needle)
		if idx < 0 {
			out.WriteString(rest)
			break
		}
		tagEnd := strings.Index(rest[idx:], ">")
		if tagEnd < 0 {
			out.WriteString(rest)
			break
		}
		tagEnd += idx + 1
		out.WriteString(rest[:idx])
		out.WriteString(replaceLinkHref(rest[idx:tagEnd], attr, href))
		rest = rest[tagEnd:]
	}
	return out.String()
}

type langQuality struct {
	lang string
	q    float64
}

func parseAcceptLanguage(header string) string {
	parts := strings.Split(header, ",")
	var items []langQuality
	for _, part := range parts {
		part = strings.TrimSpace(part)
		if part == "" {
			continue
		}
		sub := strings.Split(part, ";")
		tag := strings.TrimSpace(sub[0])
		q := 1.0
		if len(sub) > 1 {
			qPart := strings.TrimSpace(sub[1])
			if strings.HasPrefix(qPart, "q=") {
				if parsedQ, err := strconv.ParseFloat(strings.TrimPrefix(qPart, "q="), 64); err == nil {
					q = parsedQ
				}
			}
		}
		items = append(items, langQuality{lang: tag, q: q})
	}
	sort.SliceStable(items, func(i, j int) bool {
		return items[i].q > items[j].q
	})

	for _, item := range items {
		norm := normalizeLang(item.lang)
		if norm != "en" {
			return norm
		}
		lower := strings.ToLower(item.lang)
		if strings.HasPrefix(lower, "en") {
			return "en"
		}
	}
	return "en"
}

func resolveRequestLanguage(c *gin.Context) string {
	if c == nil {
		return "en"
	}
	if lang := strings.TrimSpace(c.Query("lang")); lang != "" {
		return normalizeLang(lang)
	}
	if cookie, err := c.Cookie("i18nextLng"); err == nil && cookie != "" {
		return normalizeLang(cookie)
	}
	accept := strings.TrimSpace(c.GetHeader("Accept-Language"))
	if accept != "" {
		return parseAcceptLanguage(accept)
	}
	return "en"
}

func normalizeLang(l string) string {
	l = strings.ToLower(strings.TrimSpace(l))
	if strings.HasPrefix(l, "tr") {
		return "tr"
	}
	if strings.HasPrefix(l, "zh") {
		if strings.Contains(l, "tw") || strings.Contains(l, "hk") || strings.Contains(l, "hant") {
			return "zh_TW"
		}
		return "zh_CN"
	}
	if strings.HasPrefix(l, "ja") {
		return "ja"
	}
	if strings.HasPrefix(l, "fr") {
		return "fr"
	}
	if strings.HasPrefix(l, "ru") {
		return "ru"
	}
	if strings.HasPrefix(l, "vi") {
		return "vi"
	}
	return "en"
}

func getLegalOption(baseKey, lang string) string {
	val := seoOption(baseKey + "_" + lang)
	if val == "" && (lang == "zh_CN" || lang == "zhCN") {
		val = seoOption(baseKey + "_zhCN")
		if val == "" {
			val = seoOption(baseKey + "_zh_CN")
		}
	}
	if val == "" && (lang == "zh_TW" || lang == "zhTW") {
		val = seoOption(baseKey + "_zhTW")
		if val == "" {
			val = seoOption(baseKey + "_zh_TW")
		}
	}
	// Fallback to English first before root option
	if val == "" && lang != "en" {
		val = seoOption(baseKey + "_en")
	}
	if val == "" {
		val = seoOption(baseKey)
	}
	return val
}

func RenderIndexPageForLocale(indexPage []byte, lang string, baseURL string, currentPath string) []byte {
	return renderIndexPageForLocale(indexPage, lang, baseURL, currentPath, false)
}

func renderIndexPageForLocale(indexPage []byte, lang string, baseURL string, currentPath string, explicitLang bool) []byte {
	locale := seoLocaleForLanguage(lang)
	siteName := getLegalOption("SystemName", locale.interfaceLang)
	if siteName == "" {
		siteName = common.SystemName
		if siteName == "" {
			siteName = "New API"
		}
	}
	prefix := getLegalOption("SEOTitlePrefix", locale.interfaceLang)
	title := siteName
	if prefix != "" {
		title = siteName + " - " + prefix
	}
	description := getLegalOption("SEODescription", locale.interfaceLang)
	keywords := getLegalOption("SEOKeywords", locale.interfaceLang)
	socialImage := getLegalOption("SEOSocialImage", locale.interfaceLang)
	if socialImage == "" {
		socialImage = seoOption("SEOSocialImage")
	}
	icon := getEffectiveFaviconURL(baseURL)
	page := string(RenderCustomIndexPage(indexPage, siteName, title, description, keywords, icon, socialImage))

	htmlLangRe := regexp.MustCompile(`(?is)(<html\b[^>]*\blang=")[^"]*(")`)
	if htmlLangRe.MatchString(page) {
		page = htmlLangRe.ReplaceAllString(page, `${1}`+locale.hreflang+`${2}`)
	}

	if idx := strings.Index(page, "</head>"); idx >= 0 {
		page = page[:idx] + seoAlternateLinks(baseURL, currentPath, locale.interfaceLang, explicitLang) + page[idx:]
	}

	if currentPath == "/" {
		page = renderHomeSnapshot(page, getLocalizedMiscOption("HomePageContent", locale.interfaceLang), baseURL)
	}
	return []byte(page)
}

func upsertMeta(page, attr, content string) string {
	escaped := html.EscapeString(content)
	tagPattern := regexp.MustCompile(`(?is)<meta\s+[^>]*?` + regexp.QuoteMeta(attr) + `[^>]*?>`)
	loc := tagPattern.FindStringIndex(page)
	if loc == nil {
		tag := `<meta ` + attr + ` content="` + escaped + `" />`
		if idx := strings.Index(page, "</head>"); idx >= 0 {
			return page[:idx] + "    " + tag + "\n" + page[idx:]
		}
		return page
	}
	tag := page[loc[0]:loc[1]]
	contentRe := regexp.MustCompile(`(?is)\bcontent="[^"]*"`)
	if contentRe.MatchString(tag) {
		tag = contentRe.ReplaceAllStringFunc(tag, func(string) string {
			return `content="` + escaped + `"`
		})
	} else {
		closing := strings.LastIndex(tag, "/>")
		if closing < 0 {
			closing = strings.LastIndex(tag, ">")
		}
		if closing < 0 {
			return page
		}
		tag = tag[:closing] + ` content="` + escaped + `" ` + tag[closing:]
	}
	return page[:loc[0]] + tag + page[loc[1]:]
}

func renderBlogPostIndexPage(indexPage []byte, lang, baseURL, currentPath string, explicitLang bool, title, description, coverImage string) []byte {
	page := string(renderIndexPageForLocale(indexPage, lang, baseURL, currentPath, explicitLang))
	if title != "" {
		page = replaceTagContent(page, "<title>", "</title>", html.EscapeString(title))
		page = upsertMeta(page, `name="title"`, title)
		page = upsertMeta(page, `property="og:title"`, title)
		page = upsertMeta(page, `name="twitter:title"`, title)
	}
	if description != "" {
		page = upsertMeta(page, `name="description"`, description)
		page = upsertMeta(page, `property="og:description"`, description)
		page = upsertMeta(page, `name="twitter:description"`, description)
	}
	if coverImage != "" {
		page = upsertMeta(page, `property="og:image"`, coverImage)
		page = upsertMeta(page, `name="twitter:image"`, coverImage)
	}
	page = upsertMeta(page, `property="og:type"`, "article")
	return []byte(strings.TrimSpace(page))
}

func GetLegalContent(c *gin.Context) {
	lang := resolveRequestLanguage(c)
	c.JSON(http.StatusOK, gin.H{
		"success": true,
		"data": gin.H{
			"privacy_policy":   getLegalOption("PrivacyPolicy", lang),
			"terms_of_service": getLegalOption("TermsOfService", lang),
		},
	})
}

// ServeIndex renders the SPA shell with SEO metadata applied. Rendering is
// cheap (a few string replacements) and always reflects the latest settings,
// so there is no caching here beyond the caller's Cache-Control header.
func ServeIndex(c *gin.Context, indexPage []byte) {
	c.Header("Cache-Control", "no-cache")
	lang := resolveRequestLanguage(c)
	explicitLang := strings.TrimSpace(c.Query("lang")) != ""
	path := c.Request.URL.Path
	if c.GetHeader("X-New-API-Homepage-Snapshot") == "1" && path == "/" {
		path = "/index.html"
	}
	c.Data(http.StatusOK, "text/html; charset=utf-8", renderIndexPageForLocale(indexPage, lang, siteBaseURL(c), path, explicitLang))
}

// BlogPostIndex renders the SPA shell with post-specific SEO meta for the
// /blog/:id pages so shared links unfurl with the article title and cover.
func ServeBlogIndex(c *gin.Context, indexPage []byte) {
	path := c.Request.URL.Path
	idStr := strings.TrimPrefix(path, "/blog/")
	if idStr == "" || idStr == path || strings.Contains(idStr, "/") {
		ServeIndex(c, indexPage)
		return
	}
	id, err := strconv.ParseInt(idStr, 10, 64)
	if err != nil || id <= 0 {
		ServeIndex(c, indexPage)
		return
	}
	post, err := model.GetBlogPostById(id)
	if err != nil || !post.Published {
		ServeIndex(c, indexPage)
		return
	}

	lang := resolveRequestLanguage(c)
	localized := post.ResolveBlogContent(model.NormalizeBlogLocale(lang))
	title := strings.TrimSpace(localized.Title)
	siteName := getLegalOption("SystemName", lang)
	if siteName == "" {
		siteName = common.SystemName
		if siteName == "" {
			siteName = "New API"
		}
	}
	if title == "" {
		title = siteName
	} else {
		title = title + " - " + siteName
	}
	description := strings.TrimSpace(localized.SeoDescription)
	if description == "" {
		description = strings.TrimSpace(localized.Summary)
	}
	explicitLang := strings.TrimSpace(c.Query("lang")) != ""
	page := renderBlogPostIndexPage(indexPage, lang, siteBaseURL(c), path, explicitLang, title, description, post.CoverImage)

	c.Header("Cache-Control", "no-cache")
	c.Data(http.StatusOK, "text/html; charset=utf-8", page)
}

func updateFaviconLinks(page, iconURL string) string {
	if iconURL == "" {
		iconURL = "/favicon.ico"
	}
	escapedIcon := html.EscapeString(iconURL)

	reIcon := regexp.MustCompile(`(?is)<link\s+[^>]*?rel=["']?(?:shortcut\s+)?icon["']?[^>]*?>`)
	reHref := regexp.MustCompile(`(?is)href=["'][^"']*["']`)

	hasReplaced := false
	page = reIcon.ReplaceAllStringFunc(page, func(tag string) string {
		hasReplaced = true
		if reHref.MatchString(tag) {
			return reHref.ReplaceAllString(tag, fmt.Sprintf(`href="%s"`, escapedIcon))
		}
		return strings.TrimSuffix(tag, ">") + fmt.Sprintf(` href="%s">`, escapedIcon)
	})

	if !hasReplaced {
		linkTag := fmt.Sprintf(`<link rel="icon" href="%s"><link rel="shortcut icon" href="%s">`, escapedIcon, escapedIcon)
		if idx := strings.Index(strings.ToLower(page), "<head>"); idx >= 0 {
			headEnd := idx + len("<head>")
			page = page[:headEnd] + "\n    " + linkTag + page[headEnd:]
		}
	} else if !strings.Contains(strings.ToLower(page), `rel="shortcut icon"`) {
		shortcutTag := fmt.Sprintf(`<link rel="shortcut icon" href="%s">`, escapedIcon)
		if idx := strings.Index(strings.ToLower(page), "<head>"); idx >= 0 {
			headEnd := idx + len("<head>")
			page = page[:headEnd] + "\n    " + shortcutTag + page[headEnd:]
		}
	}
	return page
}

func getEffectiveFaviconURL(serverUrl string) string {
	common.OptionMapRWMutex.RLock()
	var icon string
	for _, k := range []string{"Favicon", "Logo", "LogoDark", "general_setting.favicon", "general_setting.logo"} {
		if v := strings.TrimSpace(common.OptionMap[k]); v != "" && v != "/logo.png" && v != "logo.png" && v != "/favicon.ico" && v != "favicon.ico" {
			icon = v
			break
		}
	}
	common.OptionMapRWMutex.RUnlock()

	if icon == "" {
		if v := strings.TrimSpace(common.Favicon); v != "" && v != "/logo.png" && v != "logo.png" && v != "/favicon.ico" && v != "favicon.ico" {
			icon = v
		} else if v := strings.TrimSpace(common.Logo); v != "" && v != "/logo.png" && v != "logo.png" {
			icon = v
		}
	}

	if icon == "" && model.DB != nil {
		if opts, err := model.AllOption(); err == nil {
			for _, o := range opts {
				if (o.Key == "Favicon" || o.Key == "Logo" || o.Key == "LogoDark" || o.Key == "general_setting.favicon" || o.Key == "general_setting.logo") &&
					strings.TrimSpace(o.Value) != "" && strings.TrimSpace(o.Value) != "/logo.png" && strings.TrimSpace(o.Value) != "logo.png" &&
					strings.TrimSpace(o.Value) != "/favicon.ico" && strings.TrimSpace(o.Value) != "favicon.ico" {
					icon = strings.TrimSpace(o.Value)
					break
				}
			}
		}
	}

	if icon == "" {
		return "/favicon.ico"
	}
	if strings.HasPrefix(icon, "/") && serverUrl != "" && !strings.HasPrefix(icon, "//") {
		cleanBase := strings.TrimRight(serverUrl, "/")
		if cleanBase != "" {
			return cleanBase + icon
		}
	}
	return icon
}

func ServeFavicon(c *gin.Context) {
	c.Header("Cache-Control", "public, max-age=3600")

	scheme := "http"
	if c.Request.TLS != nil || c.GetHeader("X-Forwarded-Proto") == "https" {
		scheme = "https"
	}
	serverUrl := fmt.Sprintf("%s://%s", scheme, c.Request.Host)
	if system_setting.ServerAddress != "" && !strings.Contains(system_setting.ServerAddress, "localhost") {
		serverUrl = strings.TrimRight(system_setting.ServerAddress, "/")
	}

	effectiveFavicon := getEffectiveFaviconURL(serverUrl)
	if effectiveFavicon != "" && effectiveFavicon != "/favicon.ico" && effectiveFavicon != "favicon.ico" {
		if strings.HasPrefix(effectiveFavicon, "http://") || strings.HasPrefix(effectiveFavicon, "https://") {
			c.Redirect(http.StatusTemporaryRedirect, effectiveFavicon)
			return
		}
	}

	_, _, faviconUrl, faviconBase64 := getBranding(serverUrl)

	if faviconBase64 != "" {
		payload := faviconBase64
		if index := strings.Index(payload, ","); index >= 0 {
			payload = payload[index+1:]
		}
		if raw, err := base64.StdEncoding.DecodeString(payload); err == nil && len(raw) > 0 {
			iconData := icon.FromImage(raw)
			if len(iconData) > 0 {
				c.Data(http.StatusOK, "image/x-icon", iconData)
				return
			}
			mime := "image/png"
			if strings.HasPrefix(faviconBase64, "data:image/x-icon") || strings.HasSuffix(strings.ToLower(faviconUrl), ".ico") {
				mime = "image/x-icon"
			} else if strings.HasPrefix(faviconBase64, "data:image/svg+xml") || strings.HasSuffix(strings.ToLower(faviconUrl), ".svg") {
				mime = "image/svg+xml"
			} else if strings.HasPrefix(faviconBase64, "data:image/jpeg") || strings.HasSuffix(strings.ToLower(faviconUrl), ".jpg") {
				mime = "image/jpeg"
			}
			c.Data(http.StatusOK, mime, raw)
			return
		}
	}

	for _, p := range []string{
		filepath.Join("web", "dist", "favicon.ico"),
		filepath.Join("web", "public", "favicon.ico"),
		"favicon.ico",
	} {
		if data, err := os.ReadFile(p); err == nil && len(data) > 0 {
			c.Data(http.StatusOK, "image/x-icon", data)
			return
		}
	}

	c.Status(http.StatusNotFound)
}

// ServeLogo serves or redirects to the configured site logo/favicon, falling back to the bundled logo.png.
func ServeLogo(c *gin.Context) {
	c.Header("Cache-Control", "public, max-age=3600")

	scheme := "http"
	if c.Request.TLS != nil || c.GetHeader("X-Forwarded-Proto") == "https" {
		scheme = "https"
	}
	serverUrl := fmt.Sprintf("%s://%s", scheme, c.Request.Host)
	if system_setting.ServerAddress != "" && !strings.Contains(system_setting.ServerAddress, "localhost") {
		serverUrl = strings.TrimRight(system_setting.ServerAddress, "/")
	}

	effectiveLogo := getEffectiveFaviconURL(serverUrl)
	if effectiveLogo != "" && effectiveLogo != "/favicon.ico" && effectiveLogo != "favicon.ico" && effectiveLogo != "/logo.png" {
		if strings.HasPrefix(effectiveLogo, "http://") || strings.HasPrefix(effectiveLogo, "https://") {
			c.Redirect(http.StatusTemporaryRedirect, effectiveLogo)
			return
		}
		if strings.HasPrefix(effectiveLogo, "data:") {
			if idx := strings.Index(effectiveLogo, ","); idx >= 0 {
				if raw, err := base64.StdEncoding.DecodeString(effectiveLogo[idx+1:]); err == nil && len(raw) > 0 {
					mime := http.DetectContentType(raw)
					c.Data(http.StatusOK, mime, raw)
					return
				}
			}
		}
		clean := strings.TrimPrefix(effectiveLogo, "/")
		for _, p := range []string{clean, filepath.Join("uploads", clean), filepath.Join("web", "public", clean)} {
			if data, err := os.ReadFile(p); err == nil && len(data) > 0 {
				c.Data(http.StatusOK, http.DetectContentType(data), data)
				return
			}
		}
	}

	for _, p := range []string{
		filepath.Join("web", "dist", "logo.png"),
		filepath.Join("web", "public", "logo.png"),
		"logo.png",
	} {
		if data, err := os.ReadFile(p); err == nil && len(data) > 0 {
			c.Data(http.StatusOK, "image/png", data)
			return
		}
	}

	c.Status(http.StatusNotFound)
}
