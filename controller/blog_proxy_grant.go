package controller

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	"github.com/gin-gonic/gin"
	htmlparser "golang.org/x/net/html"
)

const blogProxyGrantTTL = 5 * time.Minute

type blogProxyGrant struct {
	PostID       int64
	Locale       string
	Source       [32]byte
	Block        [32]byte
	Reader       [32]byte
	Origin       string
	FrameOrigins []string
	Methods      []string
	Expires      time.Time
	Requests     int
	Preview      bool
}

// Grants are deliberately bounded, short-lived and process-local. A restart or
// another instance without this grant fails closed; the reader can renew it.
var blogProxyGrants = struct {
	sync.Mutex
	items map[[32]byte]*blogProxyGrant
}{items: make(map[[32]byte]*blogProxyGrant)}

var blogProxyLoadPost = model.GetBlogPostById

type blogServerBlock struct {
	HTML    string
	Origin  string
	Methods []string
}

var blogBlockFence = regexp.MustCompile("(?i)^ {0,3}(`{3,}|~{3,})(interactive-html)(?:[ \\t]+(.*?))?\\s*$")
var blogOrdinaryFence = regexp.MustCompile("^\\s*(`{3,}|~{3,})")
var blogBlockTag = regexp.MustCompile(`(?i)^ {0,3}<interactive-html((?:\s+[^>]*)?)\s*>\s*$`)
var blogBlockAttribute = regexp.MustCompile(`([a-zA-Z][a-zA-Z0-9_-]*)(?:\s*=\s*(?:"([^"]*)"|'([^']*)'|([^\s"'>]+)))?`)

// This is an authorization parser, not a search for URLs in arbitrary prose.
// Only closed server-mode blocks in the published localized source grant egress.
func blogPublishedServerBlocks(source string) []blogServerBlock {
	lines := strings.Split(strings.ReplaceAll(source, "\r\n", "\n"), "\n")
	var blocks []blogServerBlock
	var ordinaryFence string
	for i := 0; i < len(lines); i++ {
		line := strings.TrimSpace(lines[i])
		if ordinaryFence != "" {
			if len(line) >= len(ordinaryFence) && strings.Trim(line, ordinaryFence[:1]) == "" {
				ordinaryFence = ""
			}
			continue
		}
		var tokens []string
		var closeLine string
		if match := blogBlockFence.FindStringSubmatch(lines[i]); match != nil {
			tokens = strings.Fields(match[3])
			closeLine = match[1]
		} else if match := blogBlockTag.FindStringSubmatch(lines[i]); match != nil {
			for _, attr := range blogBlockAttribute.FindAllStringSubmatch(match[1], -1) {
				value := "true"
				for _, candidate := range attr[2:] {
					if candidate != "" {
						value = candidate
						break
					}
				}
				key := strings.ToLower(attr[1])
				if key == "url" || key == "src" || key == "endpoint" {
					tokens = append(tokens, value)
				} else {
					tokens = append(tokens, key+"="+value)
				}
			}
			closeLine = "</interactive-html>"
		} else if strings.HasPrefix(strings.ToLower(line), "<<<interactive-html ") {
			tokens = strings.Fields(line[len("<<<interactive-html "):])
			closeLine = "EOF"
		} else if strings.HasPrefix(strings.ToLower(line), "<<<eof interactive-html ") {
			tokens = strings.Fields(line[len("<<<EOF interactive-html "):])
			closeLine = "EOF"
		} else {
			if match := blogOrdinaryFence.FindStringSubmatch(lines[i]); match != nil {
				ordinaryFence = match[1]
			}
			continue
		}
		end := i + 1
		for ; end < len(lines); end++ {
			closing := strings.TrimSpace(lines[end])
			if strings.EqualFold(closing, closeLine) || (closeLine == "EOF" && closing == "EOF;") ||
				((closeLine[0] == '`' || closeLine[0] == '~') && len(closing) >= len(closeLine) && strings.Trim(closing, closeLine[:1]) == "") {
				break
			}
		}
		if end == len(lines) {
			continue
		}
		server := false
		origin := ""
		methods := []string{http.MethodGet, http.MethodHead, http.MethodPost}
		valid := true
		for _, token := range tokens {
			token = strings.ReplaceAll(strings.ReplaceAll(token, `"`, ""), "'", "")
			lower := strings.ToLower(token)
			switch lower {
			case "server", "server=true", "client=false", "mode=server", "request=server", "fetch=server":
				server = true
			case "client", "client=true", "mode=client", "request=client", "fetch=client":
				server = false
			default:
				if strings.HasPrefix(lower, "methods=") {
					methods = nil
					for _, method := range strings.Split(strings.ToUpper(token[len("methods="):]), ",") {
						if _, ok := blogProxyAllowedMethods[method]; !ok {
							valid = false
							break
						}
						methods = append(methods, method)
					}
				} else if origin == "" {
					origin = token
				} else {
					valid = false
				}
			}
		}
		parsed, err := url.Parse(origin)
		if valid && server && err == nil && parsed.Scheme == "https" && parsed.Hostname() != "" && parsed.User == nil &&
			(parsed.Path == "" || parsed.Path == "/") && parsed.RawQuery == "" && parsed.Fragment == "" && len(methods) > 0 {
			blocks = append(blocks, blogServerBlock{HTML: strings.Join(lines[i+1:end], "\n"), Origin: parsed.Scheme + "://" + strings.ToLower(parsed.Host), Methods: methods})
		}
		i = end
	}
	return blocks
}

func blogProxyReader(c *gin.Context) [32]byte {
	return sha256.Sum256([]byte(c.ClientIP() + "\x00" + c.GetHeader("User-Agent")))
}

// BlogProxyGrant is called only by the trusted blog component, never by author
// JavaScript. The custom header + exact same-origin check prevent browser CSRF.
// Anonymous readers are supported; this does not claim to distinguish a human
// anonymous reader from a bot reading the same published block.
func BlogProxyGrant(c *gin.Context) { issueBlogProxyGrant(c, false) }

// BlogProxyPreviewGrant is mounted behind AdminAuth + BlogWrite. A preview grant
// remains reader/target/method bound and expires without publishing draft content.
func BlogProxyPreviewGrant(c *gin.Context) { issueBlogProxyGrant(c, true) }

func issueBlogProxyGrant(c *gin.Context, preview bool) {
	c.Header("Cache-Control", "no-store")
	c.Writer.Header().Del("Access-Control-Allow-Origin")
	if c.Request.Method != http.MethodPost || c.GetHeader("Origin") != blogProxySiteOrigin(c) || c.GetHeader("X-Blog-Reader") != "1" ||
		(c.GetHeader("Sec-Fetch-Site") != "" && c.GetHeader("Sec-Fetch-Site") != "same-origin") {
		writeBlogProxyError(c, http.StatusForbidden, "blog reader context is required")
		return
	}
	var req struct {
		PostID int64  `json:"post_id"`
		Locale string `json:"locale"`
		HTML   string `json:"html"`
		Origin string `json:"origin"`
		Source string `json:"source"`
	}
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, blogProxyMaxBodyBytes+4096)
	if !strings.HasPrefix(c.GetHeader("Content-Type"), "application/json") || common.DecodeJson(c.Request.Body, &req) != nil || (!preview && req.PostID <= 0) {
		writeBlogProxyError(c, http.StatusBadRequest, "invalid blog block")
		return
	}
	locale := model.NormalizeBlogLocale(req.Locale)
	source := req.Source
	if !preview {
		post, err := blogProxyLoadPost(req.PostID)
		if err != nil || post == nil || !post.Published || !blogEnabled() {
			writeBlogProxyError(c, http.StatusForbidden, "a published blog block is required")
			return
		}
		source = post.ResolveBlogContent(locale).Content
	}
	for _, block := range blogPublishedServerBlocks(source) {
		if block.HTML != req.HTML || block.Origin != req.Origin || block.Origin == blogProxySiteOrigin(c) {
			continue
		}
		var random [32]byte
		if _, err := rand.Read(random[:]); err != nil {
			writeBlogProxyError(c, http.StatusServiceUnavailable, "blog reader access is unavailable")
			return
		}
		token := base64.RawURLEncoding.EncodeToString(random[:])
		now := time.Now()
		grant := &blogProxyGrant{PostID: req.PostID, Preview: preview, Locale: locale, Source: sha256.Sum256([]byte(source)), Block: sha256.Sum256([]byte(block.HTML)), Reader: blogProxyReader(c), Origin: block.Origin, Methods: block.Methods, Expires: now.Add(blogProxyGrantTTL)}
		// Frame destinations come from the authorized source, never a reader's
		// request. Additional origins grant frame reads and document form POSTs
		// only when the published block explicitly permits POST.
		grant.FrameOrigins = []string{block.Origin}
		tokens := htmlparser.NewTokenizer(strings.NewReader(block.HTML))
		base, _ := url.Parse(block.Origin + "/")
		for len(grant.FrameOrigins) < 17 {
			kind := tokens.Next()
			if kind == htmlparser.ErrorToken {
				break
			}
			if kind != htmlparser.StartTagToken && kind != htmlparser.SelfClosingTagToken {
				continue
			}
			node := tokens.Token()
			if node.Data != "iframe" {
				continue
			}
			for _, attr := range node.Attr {
				if attr.Key != "src" {
					continue
				}
				u, err := base.Parse(attr.Val)
				if err != nil || u.Scheme != "https" || u.Hostname() == "" || u.User != nil {
					continue
				}
				origin := u.Scheme + "://" + strings.ToLower(u.Host)
				if origin != blogProxySiteOrigin(c) && !slices.Contains(grant.FrameOrigins, origin) {
					grant.FrameOrigins = append(grant.FrameOrigins, origin)
				}
			}
		}
		blogProxyGrants.Lock()
		for key, old := range blogProxyGrants.items {
			if !old.Expires.After(now) {
				delete(blogProxyGrants.items, key)
			}
		}
		if len(blogProxyGrants.items) >= 2048 {
			blogProxyGrants.Unlock()
			writeBlogProxyError(c, http.StatusServiceUnavailable, "blog reader access is busy")
			return
		}
		blogProxyGrants.items[sha256.Sum256([]byte(token))] = grant
		blogProxyGrants.Unlock()
		c.JSON(http.StatusOK, gin.H{"success": true, "data": gin.H{"token": token, "expires_at": grant.Expires.Unix(), "methods": grant.Methods, "frame_origins": grant.FrameOrigins}})
		return
	}
	writeBlogProxyError(c, http.StatusForbidden, "the server block is not present in this published post")
}

func authorizeBlogProxy(c *gin.Context, method string, consume bool) (*blogProxyGrant, bool) {
	token := c.Query("cap")
	if len(token) != 43 || c.GetHeader("Origin") != "null" && !(c.Query("render") == "1" && c.GetHeader("Sec-Fetch-Dest") == "iframe") {
		writeBlogProxyError(c, http.StatusForbidden, "a blog reader grant is required")
		return nil, false
	}
	blogProxyGrants.Lock()
	stored := blogProxyGrants.items[sha256.Sum256([]byte(token))]
	if stored == nil || !stored.Expires.After(time.Now()) || stored.Reader != blogProxyReader(c) || stored.Requests >= 128 {
		blogProxyGrants.Unlock()
		writeBlogProxyError(c, http.StatusForbidden, "blog reader access expired or this operation is not allowed")
		return nil, false
	}
	grant := *stored
	if consume {
		stored.Requests++
	}
	blogProxyGrants.Unlock()
	parsed, err := url.Parse(c.Query("url"))
	allowed := err == nil && parsed != nil && parsed.User == nil
	if allowed {
		origin := parsed.Scheme + "://" + strings.ToLower(parsed.Host)
		if origin == grant.Origin {
			allowed = slices.Contains(grant.Methods, method)
		} else {
			allowed = (method == http.MethodGet || method == http.MethodHead) && slices.Contains(grant.FrameOrigins, origin)
			if c.Query("render") == "1" && method == http.MethodPost && slices.Contains(grant.Methods, method) {
				allowed = slices.Contains(grant.FrameOrigins, origin)
			}
		}
	}
	if !allowed {
		writeBlogProxyError(c, http.StatusForbidden, "the target is outside this blog block")
		return nil, false
	}
	if !grant.Preview {
		post, err := blogProxyLoadPost(grant.PostID)
		if err != nil || post == nil || !post.Published || !blogEnabled() || sha256.Sum256([]byte(post.ResolveBlogContent(grant.Locale).Content)) != grant.Source {
			writeBlogProxyError(c, http.StatusForbidden, "the published blog block changed")
			return nil, false
		}
	}
	c.Header("Access-Control-Allow-Origin", "null")
	c.Header("Vary", "Origin")
	return &grant, true
}
