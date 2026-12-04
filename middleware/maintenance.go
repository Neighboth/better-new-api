package middleware

import (
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/service"
	"github.com/QuantumNous/new-api/setting/operation_setting"
)

const maintenanceAdminBypassWindowSeconds = 15 * 60 // 15 minutes

// maintenanceAllowedPrefixes are the minimal routes reachable while maintenance
// mode is active so admins can still sign in and the maintenance screen can
// load static assets and health probes.
var maintenanceAllowedPrefixes = []string{
	"/sign-in",
	"/login",
	"/api/user/login",
	"/api/user/auth/refresh",
	"/api/user/logout",
	"/api/user/auth/logout",
	"/api/status",
	"/api/oauth",
	"/api/captcha",
	"/api/health",
	"/health",
	"/.well-known/",
	"/favicon",
	"/logo.png",
	"/robots.txt",
	"/manifest.webmanifest",
	"/sw.js",
	"/sitemap.xml",
	"/maintenance",
}

var maintenanceAllowedPaths = map[string]bool{
	"/manifest.json":    true,
	"/site.webmanifest": true,
}

// isExternalRelayAPIPath reports whether the path is an AI relay / API-key
// endpoint that must ALWAYS be rejected during maintenance mode.
func isExternalRelayAPIPath(path string) bool {
	return strings.HasPrefix(path, "/v1/") ||
		path == "/v1" ||
		strings.HasPrefix(path, "/v1beta/") ||
		strings.HasPrefix(path, "/mj/") ||
		strings.HasPrefix(path, "/suno/") ||
		strings.HasPrefix(path, "/kling/") ||
		strings.HasPrefix(path, "/aepi/") ||
		strings.HasPrefix(path, "/jimeng/") ||
		strings.HasPrefix(path, "/dashboard/billing/")
}

// MaintenanceMode enforces site-wide maintenance:
//   - All external API / relay requests are always rejected with HTTP 503 and
//     the maintenance message.
//   - Regular users and unauthenticated visitors receive a 503 JSON error for
//     API paths or the styled multi-language maintenance screen for web pages.
//   - Administrators who signed in within the last 15 minutes keep full
//     dashboard access (including `/` on refresh); after 15 minutes they are
//     returned to the maintenance screen and must sign in again.
func MaintenanceMode() gin.HandlerFunc {
	return func(c *gin.Context) {
		s := operation_setting.GetMaintenanceModeSetting()
		if !s.Enabled {
			c.Next()
			return
		}

		message := strings.TrimSpace(s.Message)
		if message == "" {
			message = "We'll be back shortly. The installation is undergoing scheduled maintenance."
		}

		path := c.Request.URL.Path

		// External API / relay endpoints are always blocked during maintenance mode.
		if isExternalRelayAPIPath(path) {
			c.Header("Retry-After", "300")
			c.AbortWithStatusJSON(http.StatusServiceUnavailable, gin.H{
				"success": false,
				"code":    "maintenance_mode",
				"message": message,
				"error": gin.H{
					"code":    "maintenance_mode",
					"message": message,
					"type":    "maintenance",
				},
			})
			return
		}

		// Administrators with a fresh login session (<= 15 minutes old) bypass
		// maintenance mode on all dashboard/web routes including `/`.
		if hasFreshAdminMaintenanceBypass(c) {
			c.Next()
			return
		}

		if maintenanceAllowedPaths[path] {
			c.Next()
			return
		}

		for _, prefix := range maintenanceAllowedPrefixes {
			if strings.HasPrefix(path, prefix) {
				c.Next()
				return
			}
		}
		if isMaintenanceAsset(path) {
			c.Next()
			return
		}

		if wantsJSON(c) {
			c.Header("Retry-After", "300")
			c.AbortWithStatusJSON(http.StatusServiceUnavailable, gin.H{
				"success": false,
				"code":    "maintenance_mode",
				"message": message,
				"error": gin.H{
					"code":    "maintenance_mode",
					"message": message,
					"type":    "maintenance",
				},
			})
			return
		}

		c.Abort()
		c.Header("Retry-After", "300")
		c.Header("Content-Type", "text/html; charset=utf-8")
		c.String(http.StatusServiceUnavailable, renderMaintenancePage(c, message, s.ETA))
	}
}

func isAdminSessionWithinMaintenanceWindow(session *model.UserSession, now int64) bool {
	if session == nil || session.Status != model.UserSessionStatusActive || session.ExpiresAt <= now {
		return false
	}
	if session.CreatedAt <= 0 {
		return false
	}
	return now-session.CreatedAt < maintenanceAdminBypassWindowSeconds
}

func hasFreshAdminMaintenanceBypass(c *gin.Context) bool {
	now := time.Now().Unix()

	// 1. Check Bearer JWT / dashboard credential first.
	// Personal Access Tokens (PAT) are deliberately NOT allowed to bypass
	// maintenance mode; administrators must authenticate with a fresh interactive
	// login session.
	user, identity, kind, err := classifyDashboardCredential(c)
	if err == nil && user != nil && user.Role >= common.RoleAdminUser && kind != dashboardCredentialPAT {
		if identity.SessionID != "" {
			if session, sErr := model.GetUserSessionCached(identity.SessionID); sErr == nil && isAdminSessionWithinMaintenanceWindow(session, now) {
				return true
			}
		}
	}

	// 2. Check HttpOnly refresh cookie (used on full page loads / refreshes).
	raw, err := c.Cookie(service.RefreshCookieName)
	if err != nil || raw == "" {
		return false
	}
	identity, err = service.ValidateRefreshCredential(raw)
	if err != nil {
		return false
	}
	session, err := model.GetUserSessionCached(identity.SessionID)
	if err != nil || !isAdminSessionWithinMaintenanceWindow(session, now) {
		return false
	}
	cookieUser, err := model.GetUserById(session.UserID, false)
	if err != nil || cookieUser == nil {
		return false
	}
	return cookieUser.Role >= common.RoleAdminUser
}

func isMaintenanceAsset(path string) bool {
	matched, err := regexp.MatchString(`^(/static/.+|/assets/.+|/fonts/.+|/img/.+|/images/.+|/files/.+|/uploads/.+)$`, strings.ToLower(path))
	if err != nil {
		return false
	}
	return matched
}

func wantsJSON(c *gin.Context) bool {
	p := c.Request.URL.Path
	if strings.HasPrefix(p, "/api/") || p == "/api" || isExternalRelayAPIPath(p) {
		return true
	}
	accept := c.GetHeader("Accept")
	return strings.Contains(accept, "application/json") && !strings.Contains(accept, "text/html")
}

func detectMaintenanceLang(c *gin.Context) string {
	if c != nil {
		if lang := strings.TrimSpace(c.Query("lang")); lang != "" {
			return normalizeMaintenanceLang(lang)
		}
		if cookie, err := c.Cookie("i18nextLng"); err == nil && strings.TrimSpace(cookie) != "" {
			return normalizeMaintenanceLang(cookie)
		}
		if al := strings.TrimSpace(c.GetHeader("Accept-Language")); al != "" {
			parts := strings.Split(al, ",")
			if len(parts) > 0 {
				return normalizeMaintenanceLang(strings.Split(parts[0], ";")[0])
			}
		}
	}
	return "en"
}

func normalizeMaintenanceLang(raw string) string {
	lower := strings.ToLower(strings.TrimSpace(raw))
	switch {
	case strings.HasPrefix(lower, "tr"):
		return "tr"
	case strings.HasPrefix(lower, "zh-tw"), strings.HasPrefix(lower, "zh-hk"), strings.HasPrefix(lower, "zh-hant"):
		return "zh-TW"
	case strings.HasPrefix(lower, "zh"):
		return "zh"
	case strings.HasPrefix(lower, "fr"):
		return "fr"
	case strings.HasPrefix(lower, "ja"):
		return "ja"
	case strings.HasPrefix(lower, "ru"):
		return "ru"
	case strings.HasPrefix(lower, "vi"):
		return "vi"
	default:
		return "en"
	}
}

func renderMaintenancePage(c *gin.Context, message string, eta int64) string {
	initialLang := detectMaintenanceLang(c)

	siteName := strings.TrimSpace(common.OptionMap["SystemName"])
	if siteName == "" {
		siteName = common.SystemName
	}
	logoLight := strings.TrimSpace(common.OptionMap["Logo"])
	logoDark := strings.TrimSpace(common.OptionMap["LogoDark"])
	if logoLight == "" && logoDark != "" {
		logoLight = logoDark
	}
	if logoDark == "" && logoLight != "" {
		logoDark = logoLight
	}

	logoHeight := 36
	if hStr := strings.TrimSpace(common.OptionMap["HeaderLogoHeight"]); hStr != "" {
		if h, err := strconv.Atoi(hStr); err == nil && h >= 16 && h <= 120 {
			logoHeight = h
		}
	}

	logoTag := ""
	if logoLight != "" && logoDark != "" {
		logoTag = `<img id="brand-logo" class="logo" data-light="` + htmlEscape(logoLight) + `" data-dark="` + htmlEscape(logoDark) + `" src="` + htmlEscape(logoLight) + `" alt="` + htmlEscape(siteName) + `" onerror="this.style.display='none'">`
	}

	hideSiteName := common.HideHeaderSiteName || common.OptionMap["HideHeaderSiteName"] == "true" || common.OptionMap["HideHeaderSiteName"] == "1"
	siteNameTag := ""
	if !hideSiteName || logoTag == "" {
		siteNameTag = `<span class="brand-name">` + htmlEscape(siteName) + `</span>`
	}

	etaBlock := ""
	if eta > 0 {
		etaBlock = `<div class="eta-card" id="eta-box">
        <div class="eta-value" id="eta-value">--:--:--</div>
        <div class="eta-label"><span id="t-eta-label">Estimated completion</span>: <span id="eta-date"></span></div>
      </div>`
	}

	return `<!DOCTYPE html>
<html lang="` + htmlEscape(initialLang) + `">
<head>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1">
<meta name="robots" content="noindex, nofollow">
<title>` + htmlEscape(siteName) + `</title>
<style>
:root {
  --bg: #ffffff;
  --muted-bg: #f4f4f5;
  --card: #ffffff;
  --border: #e4e4e7;
  --text: #09090b;
  --text-muted: #71717a;
  --primary: #18181b;
  --primary-fg: #fafafa;
  --primary-hover: #27272a;
  --accent-bg: #f4f4f5;
  --accent-text: #18181b;
  --ring: #a1a1aa;
}
html.dark {
  --bg: #09090b;
  --muted-bg: #18181b;
  --card: #09090b;
  --border: #27272a;
  --text: #fafafa;
  --text-muted: #a1a1aa;
  --primary: #fafafa;
  --primary-fg: #18181b;
  --primary-hover: #e4e4e7;
  --accent-bg: #18181b;
  --accent-text: #fafafa;
  --ring: #52525b;
}
* { box-sizing: border-box; margin: 0; padding: 0; }
body {
  min-height: 100vh;
  background: var(--bg);
  color: var(--text);
  font-family: Inter, -apple-system, BlinkMacSystemFont, "Segoe UI", Roboto, sans-serif;
  display: flex;
  flex-direction: column;
  -webkit-font-smoothing: antialiased;
}
.topbar {
  width: 100%;
  max-width: 1120px;
  margin: 0 auto;
  padding: 20px 24px;
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 16px;
}
.brand {
  display: inline-flex;
  align-items: center;
  gap: 10px;
  text-decoration: none;
  color: var(--text);
}
.logo {
  height: ` + strconv.Itoa(logoHeight) + `px;
  width: auto;
  object-fit: contain;
}
.brand-name {
  font-size: 16px;
  font-weight: 600;
  letter-spacing: -0.01em;
}
.controls {
  display: flex;
  align-items: center;
  gap: 8px;
}
.lang-select {
  height: 36px;
  padding: 0 12px;
  border-radius: 8px;
  border: 1px solid var(--border);
  background: var(--card);
  color: var(--text);
  font-size: 13px;
  font-weight: 500;
  cursor: pointer;
  outline: none;
}
.lang-select:focus {
  border-color: var(--ring);
}
main {
  flex: 1;
  display: flex;
  align-items: center;
  justify-content: center;
  padding: 24px;
}
.card {
  width: 100%;
  max-width: 480px;
  background: var(--card);
  border: 1px solid var(--border);
  border-radius: 14px;
  padding: 32px 28px;
  box-shadow: 0 1px 2px rgba(0, 0, 0, 0.04);
  text-align: center;
}
.badge {
  display: inline-flex;
  align-items: center;
  gap: 8px;
  padding: 4px 12px;
  border-radius: 999px;
  border: 1px solid var(--border);
  background: var(--muted-bg);
  color: var(--text-muted);
  font-size: 12px;
  font-weight: 500;
  margin-bottom: 18px;
}
.dot {
  width: 7px;
  height: 7px;
  border-radius: 999px;
  background: #f59e0b;
}
h1 {
  font-size: 22px;
  font-weight: 600;
  letter-spacing: -0.02em;
  margin-bottom: 10px;
}
.desc {
  font-size: 14px;
  line-height: 1.6;
  color: var(--text-muted);
  white-space: pre-wrap;
  word-break: break-word;
}
.eta-card {
  margin-top: 22px;
  padding: 16px;
  border-radius: 10px;
  border: 1px solid var(--border);
  background: var(--muted-bg);
}
.eta-value {
  font-size: 26px;
  font-weight: 700;
  font-variant-numeric: tabular-nums;
  letter-spacing: 0.02em;
}
.eta-label {
  margin-top: 6px;
  font-size: 12px;
  color: var(--text-muted);
}
.actions {
  margin-top: 24px;
  display: flex;
  align-items: center;
  justify-content: center;
  gap: 10px;
  flex-wrap: wrap;
}
.btn {
  display: inline-flex;
  align-items: center;
  justify-content: center;
  height: 38px;
  padding: 0 16px;
  border-radius: 8px;
  font-size: 13px;
  font-weight: 500;
  text-decoration: none;
  cursor: pointer;
  border: 1px solid var(--border);
  background: var(--card);
  color: var(--text);
  transition: opacity 0.15s ease, background 0.15s ease;
}
.btn:hover { background: var(--muted-bg); }
.btn-primary {
  background: var(--primary);
  color: var(--primary-fg);
  border-color: var(--primary);
}
.btn-primary:hover {
  background: var(--primary-hover);
}
.footer-note {
  margin-top: 20px;
  font-size: 12px;
  color: var(--text-muted);
}
</style>
</head>
<body>
  <header class="topbar">
    <div class="brand">` + logoTag + siteNameTag + `</div>
    <div class="controls">
      <select id="lang-select" class="lang-select" aria-label="Language">
        <option value="en">English</option>
        <option value="tr">Türkçe</option>
        <option value="zh">简体中文</option>
        <option value="zh-TW">繁體中文</option>
        <option value="fr">Français</option>
        <option value="ja">日本語</option>
        <option value="ru">Русский</option>
        <option value="vi">Tiếng Việt</option>
      </select>
    </div>
  </header>
  <main>
    <section class="card">
      <div class="badge"><span class="dot"></span><span id="t-badge">Scheduled Maintenance</span></div>
      <h1 id="t-title">System under maintenance</h1>
      <p class="desc" id="t-message">` + htmlEscape(message) + `</p>
      ` + etaBlock + `
      <div class="actions">
        <button type="button" class="btn btn-primary" id="t-refresh" onclick="window.location.reload()">Refresh Page</button>
        <a href="/sign-in" class="btn" id="t-admin">Admin Sign In</a>
      </div>
      <p class="footer-note" id="t-footer">API requests are temporarily paused during maintenance.</p>
    </section>
  </main>
<script>
(function(){
  var theme = null;
  try { theme = localStorage.getItem('vite-ui-theme') || localStorage.getItem('theme'); } catch(e) {}
  var isDark = theme === 'dark' || (theme !== 'light' && window.matchMedia && window.matchMedia('(prefers-color-scheme: dark)').matches);
  if (isDark) document.documentElement.classList.add('dark');
  var logo = document.getElementById('brand-logo');
  if (logo) {
    logo.src = isDark ? (logo.getAttribute('data-dark') || logo.getAttribute('data-light')) : (logo.getAttribute('data-light') || logo.getAttribute('data-dark'));
  }

  var dict = {
    en: { badge: 'Scheduled Maintenance', title: 'System under maintenance', refresh: 'Refresh Page', admin: 'Admin Sign In', eta: 'Estimated completion', footer: 'API requests are temporarily paused during maintenance.' },
    tr: { badge: 'Planlı Bakım', title: 'Sistem bakımda', refresh: 'Sayfayı Yenile', admin: 'Yönetici Girişi', eta: 'Tahmini tamamlanma', footer: 'Bakım süresince tüm API istekleri geçici olarak durdurulmuştur.' },
    zh: { badge: '计划维护中', title: '系统正在维护', refresh: '刷新页面', admin: '管理员登录', eta: '预计完成时间', footer: '维护期间所有 API 请求已暂时停止。' },
    'zh-TW': { badge: '排程維護中', title: '系統維護中', refresh: '重新整理', admin: '管理員登入', eta: '預計完成時間', footer: '維護期間所有 API 請求已暫時停止。' },
    fr: { badge: 'Maintenance planifiée', title: 'Système en maintenance', refresh: 'Actualiser', admin: 'Connexion admin', eta: 'Fin estimée', footer: 'Les requêtes API sont temporairement suspendues pendant la maintenance.' },
    ja: { badge: '定期メンテナンス', title: 'メンテナンス中です', refresh: '再読み込み', admin: '管理者ログイン', eta: '完了予定時刻', footer: 'メンテナンス中はすべての API リクエストが一時停止されます。' },
    ru: { badge: 'Плановое обслуживание', title: 'Технические работы', refresh: 'Обновить', admin: 'Вход для админа', eta: 'Ожидаемое завершение', footer: 'Во время обслуживания все API-запросы временно приостановлены.' },
    vi: { badge: 'Bảo trì định kỳ', title: 'Hệ thống đang bảo trì', refresh: 'Tải lại trang', admin: 'Đăng nhập quản trị', eta: 'Dự kiến hoàn tất', footer: 'Tất cả yêu cầu API tạm dừng trong thời gian bảo trì.' }
  };

  var sel = document.getElementById('lang-select');
  var storedLang = '';
  try { storedLang = localStorage.getItem('i18nextLng') || ''; } catch(e) {}
  var lang = '` + htmlEscape(initialLang) + `';
  if (storedLang && dict[storedLang]) lang = storedLang;
  else if (storedLang && dict[storedLang.split('-')[0]]) lang = storedLang.split('-')[0];

  function applyLang(code) {
    var t = dict[code] || dict.en;
    document.documentElement.lang = code;
    document.getElementById('t-badge').textContent = t.badge;
    document.getElementById('t-title').textContent = t.title;
    document.getElementById('t-refresh').textContent = t.refresh;
    document.getElementById('t-admin').textContent = t.admin;
    document.getElementById('t-footer').textContent = t.footer;
    var etaEl = document.getElementById('t-eta-label');
    if (etaEl) etaEl.textContent = t.eta;
    if (sel) sel.value = code;
    try { localStorage.setItem('i18nextLng', code); } catch(e) {}
    document.cookie = 'i18nextLng=' + encodeURIComponent(code) + '; path=/; max-age=31536000; SameSite=Lax';
  }
  applyLang(lang);
  if (sel) {
    sel.addEventListener('change', function() { applyLang(sel.value); });
  }

  var etaTs = ` + strconv.FormatInt(eta, 10) + `;
  if (etaTs > 0) {
    var dateEl = document.getElementById('eta-date');
    var valEl = document.getElementById('eta-value');
    if (dateEl) dateEl.textContent = new Date(etaTs * 1000).toLocaleString();
    function tick() {
      var diff = Math.max(0, etaTs - Math.floor(Date.now() / 1000));
      var h = String(Math.floor(diff / 3600)).padStart(2, '0');
      var m = String(Math.floor((diff % 3600) / 60)).padStart(2, '0');
      var s = String(diff % 60).padStart(2, '0');
      if (valEl) valEl.textContent = h + ':' + m + ':' + s;
    }
    tick();
    setInterval(tick, 1000);
  }
})();
</script>
</body>
</html>`
}

func htmlEscape(s string) string {
	r := strings.NewReplacer(
		"&", "&amp;",
		"<", "&lt;",
		">", "&gt;",
		`"`, "&quot;",
		"'", "&#39;",
	)
	return r.Replace(s)
}
