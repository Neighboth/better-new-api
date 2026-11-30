package middleware

import (
	"fmt"
	"html"
	"net/http"
	"strings"

	"github.com/QuantumNous/new-api/model"
	"github.com/gin-gonic/gin"
)

// BannedIPWall blocks banned IP addresses from accessing any part of the site
// (frontend pages, APIs, relay endpoints, live support, uploads), returning a
// plain 403 Forbidden page with the ban reason and a 1-per-day appeal form.
func BannedIPWall() gin.HandlerFunc {
	return func(c *gin.Context) {
		path := c.Request.URL.Path
		// Allow only the appeal submission and ban status endpoints so banned
		// visitors can submit their once-daily appeal from the 403 page.
		if path == "/api/public/ip-ban/appeal" || path == "/api/public/ip-ban/status" {
			c.Next()
			return
		}

		clientIP := c.ClientIP()
		ban := model.GetBannedIPFast(clientIP)
		if ban == nil || ban.Id <= 0 {
			c.Next()
			return
		}

		reason := strings.TrimSpace(ban.Reason)
		if reason == "" {
			reason = "Access restricted by administrator"
		}

		accept := strings.ToLower(c.GetHeader("Accept"))
		isAPIRoute := strings.HasPrefix(path, "/api/") ||
			strings.HasPrefix(path, "/v1/") ||
			strings.HasPrefix(path, "/pg/") ||
			strings.HasPrefix(path, "/mj/") ||
			strings.HasPrefix(path, "/suno/")
		if isAPIRoute || (strings.Contains(accept, "application/json") && !strings.Contains(accept, "text/html")) {
			c.AbortWithStatusJSON(http.StatusForbidden, gin.H{
				"success": false,
				"code":    "IP_BANNED",
				"message": "Access denied: your IP address has been banned.",
				"ip":      ban.IP,
				"reason":  reason,
			})
			return
		}

		isTR := strings.Contains(strings.ToLower(c.GetHeader("Accept-Language")), "tr")
		pageHTML := renderBannedIPPage(ban.IP, reason, isTR)
		c.Header("Content-Type", "text/html; charset=utf-8")
		c.Header("X-Content-Type-Options", "nosniff")
		c.Header("X-Frame-Options", "DENY")
		c.Header("Cache-Control", "no-store")
		c.String(http.StatusForbidden, pageHTML)
		c.Abort()
	}
}

func renderBannedIPPage(ip string, reason string, isTR bool) string {
	escIP := html.EscapeString(ip)
	escReason := html.EscapeString(reason)

	title := "403 Forbidden - Access Restricted"
	heading := "Access Restricted (403)"
	subtitle := "Your IP address has been blocked from accessing this service."
	ipLabel := "IP Address"
	reasonLabel := "Reason"
	appealHeading := "Submit an Appeal"
	appealNote := "If you believe this block was made in error, you may submit at most 1 appeal per 24 hours."
	emailLabel := "Email Address"
	emailPlaceholder := "you@example.com"
	msgLabel := "Appeal Message"
	msgPlaceholder := "Explain why your IP should be unbanned..."
	submitBtn := "Submit Appeal"
	sendingText := "Submitting..."
	okText := "Your appeal has been submitted and will be reviewed by an administrator."
	errFallback := "Failed to submit appeal. Please try again later."

	if isTR {
		title = "403 Yasak - Erişim Engellendi"
		heading = "Erişim Engellendi (403)"
		subtitle = "IP adresinizin bu siteye erişimi engellenmiştir."
		ipLabel = "IP Adresi"
		reasonLabel = "Engelleme Sebebi"
		appealHeading = "İtiraz Formu"
		appealNote = "Bu engellemenin hatalı olduğunu düşünüyorsanız günde en fazla 1 itiraz gönderebilirsiniz."
		emailLabel = "E-posta Adresi"
		emailPlaceholder = "ornek@eposta.com"
		msgLabel = "İtiraz Metni"
		msgPlaceholder = "IP engelinizin neden kaldırılması gerektiğini açıklayın..."
		submitBtn = "İtiraz Gönder"
		sendingText = "Gönderiliyor..."
		okText = "İtirazınız alındı ve yöneticiler tarafından incelenecektir."
		errFallback = "İtiraz gönderilemedi. Lütfen daha sonra tekrar deneyin."
	}

	return fmt.Sprintf(`<!DOCTYPE html>
<html lang="%s">
<head>
  <meta charset="utf-8" />
  <meta name="viewport" content="width=device-width, initial-scale=1" />
  <meta name="robots" content="noindex, nofollow" />
  <title>%s</title>
  <style>
    :root { color-scheme: light dark; }
    * { box-sizing: border-box; }
    body {
      margin: 0;
      min-height: 100vh;
      font-family: -apple-system, BlinkMacSystemFont, "Segoe UI", Roboto, Inter, sans-serif;
      background: #f8fafc;
      color: #0f172a;
      display: flex;
      align-items: center;
      justify-content: center;
      padding: 24px 16px;
    }
    @media (prefers-color-scheme: dark) {
      body { background: #09090b; color: #f4f4f5; }
      .card { background: #18181b !important; border-color: #27272a !important; }
      .info-box { background: #27272a !important; border-color: #3f3f46 !important; }
      input, textarea { background: #09090b !important; border-color: #3f3f46 !important; color: #f4f4f5 !important; }
      .muted { color: #a1a1aa !important; }
    }
    .card {
      width: 100%%;
      max-width: 520px;
      background: #ffffff;
      border: 1px solid #e2e8f0;
      border-radius: 16px;
      padding: 28px;
      box-shadow: 0 12px 32px rgba(15, 23, 42, 0.08);
    }
    .badge {
      display: inline-block;
      padding: 4px 10px;
      border-radius: 999px;
      background: rgba(220, 38, 38, 0.12);
      color: #dc2626;
      font-size: 12px;
      font-weight: 700;
      letter-spacing: 0.04em;
    }
    h1 { margin: 12px 0 6px; font-size: 22px; line-height: 1.3; }
    p { margin: 0; font-size: 14px; line-height: 1.5; }
    .muted { color: #64748b; }
    .info-box {
      margin-top: 18px;
      padding: 14px 16px;
      border-radius: 10px;
      background: #f8fafc;
      border: 1px solid #e2e8f0;
      display: grid;
      gap: 10px;
    }
    .row-label { font-size: 11px; text-transform: uppercase; letter-spacing: 0.05em; font-weight: 600; color: #64748b; }
    .row-val { font-size: 14px; font-weight: 600; word-break: break-word; margin-top: 2px; }
    .mono { font-family: ui-monospace, SFMono-Regular, Menlo, Monaco, Consolas, monospace; }
    hr { border: 0; border-top: 1px solid rgba(148, 163, 184, 0.25); margin: 22px 0; }
    h2 { margin: 0 0 6px; font-size: 16px; }
    form { margin-top: 14px; display: grid; gap: 12px; }
    label { display: block; font-size: 12px; font-weight: 600; margin-bottom: 4px; }
    input, textarea {
      width: 100%%;
      border: 1px solid #cbd5e1;
      border-radius: 8px;
      padding: 10px 12px;
      font-size: 14px;
      font-family: inherit;
      background: #ffffff;
      color: #0f172a;
    }
    textarea { min-height: 96px; resize: vertical; }
    button {
      border: 0;
      border-radius: 8px;
      padding: 10px 16px;
      font-size: 14px;
      font-weight: 600;
      background: #0f172a;
      color: #ffffff;
      cursor: pointer;
    }
    @media (prefers-color-scheme: dark) {
      button { background: #fafafa; color: #09090b; }
    }
    button:disabled { opacity: 0.6; cursor: not-allowed; }
    .status { display: none; padding: 10px 12px; border-radius: 8px; font-size: 13px; }
    .status.ok { display: block; background: rgba(16, 185, 129, 0.14); color: #059669; }
    .status.err { display: block; background: rgba(220, 38, 38, 0.14); color: #dc2626; }
  </style>
</head>
<body>
  <main class="card">
    <span class="badge">HTTP 403</span>
    <h1>%s</h1>
    <p class="muted">%s</p>

    <div class="info-box">
      <div>
        <div class="row-label">%s</div>
        <div class="row-val mono">%s</div>
      </div>
      <div>
        <div class="row-label">%s</div>
        <div class="row-val">%s</div>
      </div>
    </div>

    <hr />

    <h2>%s</h2>
    <p class="muted">%s</p>

    <form id="appeal-form">
      <div>
        <label for="email">%s</label>
        <input id="email" name="email" type="email" required maxlength="250" placeholder="%s" />
      </div>
      <div>
        <label for="message">%s</label>
        <textarea id="message" name="message" required minlength="5" maxlength="4000" placeholder="%s"></textarea>
      </div>
      <div id="status" class="status"></div>
      <button id="submit-btn" type="submit">%s</button>
    </form>
  </main>

  <script>
    (function () {
      var form = document.getElementById('appeal-form');
      var btn = document.getElementById('submit-btn');
      var statusEl = document.getElementById('status');
      form.addEventListener('submit', async function (e) {
        e.preventDefault();
        btn.disabled = true;
        btn.textContent = %q;
        statusEl.className = 'status';
        statusEl.textContent = '';
        try {
          var res = await fetch('/api/public/ip-ban/appeal', {
            method: 'POST',
            headers: { 'Content-Type': 'application/json' },
            body: JSON.stringify({
              email: document.getElementById('email').value.trim(),
              message: document.getElementById('message').value.trim()
            })
          });
          var data = await res.json().catch(function () { return {}; });
          if (res.ok && data && data.success) {
            statusEl.className = 'status ok';
            statusEl.textContent = %q;
            form.reset();
          } else {
            statusEl.className = 'status err';
            statusEl.textContent = (data && data.message) ? data.message : %q;
            btn.disabled = false;
            btn.textContent = %q;
          }
        } catch (err) {
          statusEl.className = 'status err';
          statusEl.textContent = %q;
          btn.disabled = false;
          btn.textContent = %q;
        }
      });
    })();
  </script>
</body>
</html>`,
		func() string {
			if isTR {
				return "tr"
			}
			return "en"
		}(),
		title, heading, subtitle,
		ipLabel, escIP,
		reasonLabel, escReason,
		appealHeading, appealNote,
		emailLabel, emailPlaceholder,
		msgLabel, msgPlaceholder,
		submitBtn,
		sendingText, okText, errFallback, submitBtn, errFallback, submitBtn,
	)
}
