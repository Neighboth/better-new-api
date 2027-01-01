// Package clientprofile provides ready-made upstream client identity presets.
//
// A channel can send the User-Agent and identity headers of a known coding
// agent, SDK, desktop application or browser upstream. Presets are templates
// for compatibility testing and routing; they do not prove that an upstream
// accepts the impersonated client. A channel may also configure its own
// headers, which override preset values.
package clientprofile

import (
	"fmt"
	"net/http"
	"regexp"
	"sort"
	"strings"
)

// Profile is one selectable client identity.
type Profile struct {
	ID       string            `json:"id"`
	Name     string            `json:"name"`
	Category string            `json:"category"`
	Headers  map[string]string `json:"headers"`
}

// Summary is the catalog entry returned to the channel editor. Header values
// stay on the server; the editor only needs the stable id and a readable name.
type Summary struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	Category string `json:"category"`
}

// CustomProfileID selects no preset and applies only channel custom headers.
const CustomProfileID = "custom"

const (
	maxProfileIDLength    = 80
	maxClientProfiles     = 16
	maxCustomHeaders      = 64
	maxHeaderNameLength   = 128
	maxHeaderValueLength  = 2048
	maxCustomHeadersBytes = 32 * 1024
)

var (
	profileList    []Profile
	summaryList    []Summary
	profileByID    map[string]Profile
	profileIDExpr  = regexp.MustCompile(`^[a-z0-9][a-z0-9._-]*$`)
	headerNameExpr = regexp.MustCompile(`^[!#$%&'*+\-.^_` + "`" + `|~0-9A-Za-z]+$`)
)

// forbiddenHeaderNames cannot be set by a client profile. Hop-by-hop headers
// and body framing are owned by the HTTP client, and credentials are managed by
// the channel key or the explicit header-override editor.
var forbiddenHeaderNames = map[string]struct{}{
	"host":                {},
	"content-length":      {},
	"connection":          {},
	"keep-alive":          {},
	"proxy-authenticate":  {},
	"proxy-authorization": {},
	"te":                  {},
	"trailer":             {},
	"transfer-encoding":   {},
	"upgrade":             {},
	"cookie":              {},
	"authorization":       {},
	"x-api-key":           {},
	"x-goog-api-key":      {},
}

type platformSpec struct {
	slug string
	ua   string
	os   string
	arch string
}

var platforms = []platformSpec{
	{slug: "windows", ua: "Windows NT 10.0; Win64; x64", os: "Windows", arch: "x64"},
	{slug: "macos", ua: "Macintosh; Intel Mac OS X 10_15_7", os: "MacOS", arch: "arm64"},
	{slug: "linux", ua: "X11; Linux x86_64", os: "Linux", arch: "x64"},
}

type clientSpec struct {
	slug        string
	name        string
	category    string
	template    string
	versions    []string
	perPlatform bool
	extra       func(version string, platform platformSpec) map[string]string
}

var agentClients = []clientSpec{
	// Official dsh-llm attribution.ts and package metadata, developer preview.
	{slug: "deepseek-harness", name: "DeepSeek Harness", category: "Coding agents", template: "deepseek-harness/{version} (+https://github.com/deepseek-ai/deepseek-harness)", versions: []string{"0.4.1-alpha.1"}},
	{slug: "codex", name: "Codex", category: "Coding agents", template: "codex_cli_rs/{version} ({platform})", versions: []string{"0.55.0", "0.50.0"}, perPlatform: true},
	{slug: "claude-code", name: "Claude Code", category: "Coding agents", template: "claude-cli/{version} (external, cli)", versions: []string{"2.0.30", "1.0.60"}},
	{slug: "cursor", name: "Cursor", category: "Coding agents", template: "cursor/{version} ({platform})", versions: []string{"2.1.0", "1.7.0"}, perPlatform: true},
	{slug: "windsurf", name: "Windsurf", category: "Coding agents", template: "windsurf/{version} ({platform})", versions: []string{"1.12.0", "1.8.0"}, perPlatform: true},
	{slug: "cline", name: "Cline", category: "Coding agents", template: "cline/{version}", versions: []string{"3.38.0", "3.20.0"}},
	{slug: "roo-code", name: "Roo Code", category: "Coding agents", template: "roo-code/{version}", versions: []string{"3.30.0", "3.20.0"}},
	{slug: "continue", name: "Continue", category: "Coding agents", template: "continue/{version}", versions: []string{"1.2.0", "0.9.0"}},
	{slug: "aider", name: "Aider", category: "Coding agents", template: "aider/{version}", versions: []string{"0.86.0", "0.75.0"}},
	{slug: "opencode", name: "OpenCode", category: "Coding agents", template: "opencode/{version}", versions: []string{"1.0.0", "0.15.0"}},
	{slug: "gemini-cli", name: "Gemini CLI", category: "Coding agents", template: "gemini-cli/{version} ({platform})", versions: []string{"0.20.0", "0.10.0"}, perPlatform: true},
	{slug: "qwen-code", name: "Qwen Code", category: "Coding agents", template: "qwen-code/{version}", versions: []string{"0.5.0", "0.3.0"}},
	{slug: "crush", name: "Crush", category: "Coding agents", template: "crush/{version}", versions: []string{"0.20.0", "0.10.0"}},
	{slug: "goose", name: "Goose", category: "Coding agents", template: "goose/{version}", versions: []string{"1.10.0", "1.0.0"}},
	{slug: "amp", name: "Amp", category: "Coding agents", template: "amp/{version}", versions: []string{"0.5.0", "0.3.0"}},
	{slug: "openhands", name: "OpenHands", category: "Coding agents", template: "OpenHands/{version}", versions: []string{"0.60.0", "0.40.0"}},
	{slug: "zed", name: "Zed", category: "Coding agents", template: "zed/{version} ({platform})", versions: []string{"0.210.0", "0.180.0"}, perPlatform: true},
	{slug: "factory-droid", name: "Factory Droid", category: "Coding agents", template: "droid/{version}", versions: []string{"0.30.0", "0.20.0"}},
	{slug: "kiro", name: "Kiro", category: "Coding agents", template: "kiro/{version}", versions: []string{"0.5.0", "0.3.0"}},
	{slug: "trae", name: "Trae", category: "Coding agents", template: "trae/{version}", versions: []string{"1.0.0", "0.9.0"}},
	{slug: "void", name: "Void", category: "Coding agents", template: "void/{version}", versions: []string{"1.0.0", "0.8.0"}},
	{slug: "codebuff", name: "Codebuff", category: "Coding agents", template: "codebuff/{version}", versions: []string{"0.10.0", "0.8.0"}},
	{slug: "augment", name: "Augment Code", category: "Coding agents", template: "augment/{version}", versions: []string{"0.20.0", "0.15.0"}},
	{slug: "kodu", name: "Kodu", category: "Coding agents", template: "kodu/{version}", versions: []string{"0.5.0", "0.3.0"}},
	{slug: "pebble", name: "Pebble", category: "Coding agents", template: "pebble/{version}", versions: []string{"0.3.0", "0.2.0"}},
	{slug: "firebender", name: "Firebender", category: "Coding agents", template: "firebender/{version}", versions: []string{"0.4.0", "0.3.0"}},
}

var sdkClients = []clientSpec{
	{slug: "openai-python", name: "OpenAI Python SDK", category: "SDKs", template: "OpenAI/Python {version}", versions: []string{"1.99.0", "1.68.0"}, perPlatform: true, extra: stainless("python", "CPython", "3.12.7")},
	{slug: "openai-node", name: "OpenAI Node SDK", category: "SDKs", template: "OpenAI/NodeJS {version}", versions: []string{"5.20.0", "4.70.0"}, perPlatform: true, extra: stainless("js", "node", "22.9.0")},
	{slug: "openai-go", name: "OpenAI Go SDK", category: "SDKs", template: "OpenAI/Go {version}", versions: []string{"1.20.0", "1.0.0"}},
	{slug: "openai-java", name: "OpenAI Java SDK", category: "SDKs", template: "OpenAI/Java {version}", versions: []string{"4.0.0", "3.10.0"}},
	{slug: "openai-dotnet", name: "OpenAI .NET SDK", category: "SDKs", template: "OpenAI/.NET {version}", versions: []string{"2.4.0", "2.0.0"}},
	{slug: "anthropic-python", name: "Anthropic Python SDK", category: "SDKs", template: "Anthropic/Python {version}", versions: []string{"0.68.0", "0.40.0"}, perPlatform: true, extra: stainless("python", "CPython", "3.12.7")},
	{slug: "anthropic-node", name: "Anthropic Node SDK", category: "SDKs", template: "Anthropic/NodeJS {version}", versions: []string{"0.60.0", "0.30.0"}, perPlatform: true, extra: stainless("js", "node", "22.9.0")},
	{slug: "google-genai-python", name: "Google GenAI Python SDK", category: "SDKs", template: "google-genai-sdk/{version} gl-python/3.12.7", versions: []string{"1.30.0", "1.0.0"}},
	{slug: "google-genai-node", name: "Google GenAI Node SDK", category: "SDKs", template: "google-genai-sdk/{version} gl-node/22.9.0", versions: []string{"1.30.0", "1.0.0"}},
	{slug: "litellm", name: "LiteLLM", category: "SDKs", template: "litellm/{version}", versions: []string{"1.75.0", "1.60.0"}},
	{slug: "langchain", name: "LangChain", category: "SDKs", template: "langchain/{version}", versions: []string{"0.3.27", "0.2.40"}},
	{slug: "llama-index", name: "LlamaIndex", category: "SDKs", template: "llama-index/{version}", versions: []string{"0.14.0", "0.12.0"}},
	{slug: "vercel-ai", name: "Vercel AI SDK", category: "SDKs", template: "ai/{version}", versions: []string{"5.0.0", "4.3.0"}},
	{slug: "openrouter", name: "OpenRouter SDK", category: "SDKs", template: "OpenRouter/{version}", versions: []string{"0.5.0", "0.3.0"}},
	{slug: "pydantic-ai", name: "PydanticAI", category: "SDKs", template: "pydantic-ai/{version}", versions: []string{"0.8.0", "0.5.0"}},
	{slug: "crewai", name: "CrewAI", category: "SDKs", template: "crewai/{version}", versions: []string{"0.175.0", "0.150.0"}},
	{slug: "autogen", name: "AutoGen", category: "SDKs", template: "autogen/{version}", versions: []string{"0.7.0", "0.5.0"}},
	{slug: "semantic-kernel", name: "Semantic Kernel", category: "SDKs", template: "semantic-kernel/{version}", versions: []string{"1.40.0", "1.20.0"}},
	{slug: "haystack", name: "Haystack", category: "SDKs", template: "haystack/{version}", versions: []string{"2.15.0", "2.8.0"}},
	{slug: "instructor", name: "Instructor", category: "SDKs", template: "instructor/{version}", versions: []string{"1.10.0", "1.5.0"}},
}

var appClients = []clientSpec{
	{slug: "chatbox", name: "Chatbox", category: "Desktop apps", template: "Chatbox/{version} ({platform})", versions: []string{"1.15.0", "1.10.0"}, perPlatform: true},
	{slug: "lobe-chat", name: "LobeChat", category: "Desktop apps", template: "LobeChat/{version} ({platform})", versions: []string{"1.130.0", "1.100.0"}, perPlatform: true},
	{slug: "nextchat", name: "NextChat", category: "Desktop apps", template: "NextChat/{version} ({platform})", versions: []string{"2.16.0", "2.15.0"}, perPlatform: true},
	{slug: "open-webui", name: "Open WebUI", category: "Desktop apps", template: "OpenWebUI/{version} ({platform})", versions: []string{"0.6.30", "0.5.20"}, perPlatform: true},
	{slug: "librechat", name: "LibreChat", category: "Desktop apps", template: "LibreChat/{version} ({platform})", versions: []string{"0.8.0", "0.7.5"}, perPlatform: true},
	{slug: "cherry-studio", name: "Cherry Studio", category: "Desktop apps", template: "CherryStudio/{version} ({platform})", versions: []string{"1.6.0", "1.4.0"}, perPlatform: true},
	{slug: "jan", name: "Jan", category: "Desktop apps", template: "Jan/{version} ({platform})", versions: []string{"0.6.0", "0.5.15"}, perPlatform: true},
	{slug: "msty", name: "Msty", category: "Desktop apps", template: "Msty/{version} ({platform})", versions: []string{"2.5.0", "2.0.0"}, perPlatform: true},
	{slug: "chatwise", name: "ChatWise", category: "Desktop apps", template: "ChatWise/{version} ({platform})", versions: []string{"0.9.0", "0.8.0"}, perPlatform: true},
	{slug: "typingmind", name: "TypingMind", category: "Desktop apps", template: "TypingMind/{version} ({platform})", versions: []string{"1.8.0", "1.6.0"}, perPlatform: true},
	{slug: "big-agi", name: "Big-AGI", category: "Desktop apps", template: "BigAGI/{version} ({platform})", versions: []string{"1.16.0", "1.14.0"}, perPlatform: true},
	{slug: "witsy", name: "Witsy", category: "Desktop apps", template: "Witsy/{version} ({platform})", versions: []string{"1.30.0", "1.20.0"}, perPlatform: true},
	{slug: "enchanted", name: "Enchanted", category: "Desktop apps", template: "Enchanted/{version} ({platform})", versions: []string{"0.2.0", "0.1.5"}, perPlatform: true},
	{slug: "page-assist", name: "Page Assist", category: "Desktop apps", template: "PageAssist/{version} ({platform})", versions: []string{"1.5.0", "1.3.0"}, perPlatform: true},
	{slug: "chatall", name: "ChatALL", category: "Desktop apps", template: "ChatALL/{version} ({platform})", versions: []string{"1.60.0", "1.50.0"}, perPlatform: true},
	{slug: "hollama", name: "Hollama", category: "Desktop apps", template: "Hollama/{version} ({platform})", versions: []string{"0.30.0", "0.20.0"}, perPlatform: true},
	{slug: "anything-llm", name: "AnythingLLM", category: "Desktop apps", template: "AnythingLLM/{version} ({platform})", versions: []string{"1.9.0", "1.7.0"}, perPlatform: true},
	{slug: "dify", name: "Dify", category: "Desktop apps", template: "Dify/{version} ({platform})", versions: []string{"1.8.0", "1.5.0"}, perPlatform: true},
	{slug: "flowise", name: "Flowise", category: "Desktop apps", template: "Flowise/{version} ({platform})", versions: []string{"3.0.0", "2.2.0"}, perPlatform: true},
	{slug: "n8n", name: "n8n", category: "Desktop apps", template: "n8n/{version} ({platform})", versions: []string{"1.110.0", "1.90.0"}, perPlatform: true},
}

var browserClients = []clientSpec{
	{slug: "chrome", name: "Google Chrome", category: "Browsers", template: "Mozilla/5.0 ({platform}) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/{version} Safari/537.36", versions: []string{"143.0.0.0", "142.0.0.0"}, perPlatform: true},
	{slug: "edge", name: "Microsoft Edge", category: "Browsers", template: "Mozilla/5.0 ({platform}) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/{version} Safari/537.36 Edg/{version}", versions: []string{"143.0.0.0", "142.0.0.0"}, perPlatform: true},
	{slug: "firefox", name: "Mozilla Firefox", category: "Browsers", template: "Mozilla/5.0 ({platform}; rv:{version}) Gecko/20100101 Firefox/{version}", versions: []string{"145.0", "144.0"}, perPlatform: true},
	{slug: "safari", name: "Apple Safari", category: "Browsers", template: "Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/605.1.15 (KHTML, like Gecko) Version/{version} Safari/605.1.15", versions: []string{"26.2", "26.1"}},
}

func init() {
	profileByID = make(map[string]Profile)
	for _, spec := range allClientSpecs() {
		buildProfiles(spec)
	}
	sort.Slice(profileList, func(i, j int) bool {
		if profileList[i].Category != profileList[j].Category {
			return profileList[i].Category < profileList[j].Category
		}
		if profileList[i].Name != profileList[j].Name {
			return profileList[i].Name < profileList[j].Name
		}
		return profileList[i].ID < profileList[j].ID
	})
	buildSummaries()
}

// buildSummaries offers one short-named entry per client family using its
// first (newest) version and default platform. Versioned profiles stay valid
// for channels that already pinned a specific build.
func buildSummaries() {
	summaryList = make([]Summary, 0, len(agentClients)+len(sdkClients)+len(appClients)+len(browserClients))
	for _, spec := range allClientSpecs() {
		if len(spec.versions) == 0 {
			continue
		}
		id := preferredProfileID(spec)
		if _, ok := profileByID[id]; !ok {
			continue
		}
		summaryList = append(summaryList, Summary{
			ID:       id,
			Name:     spec.name,
			Category: spec.category,
		})
	}
}

func preferredProfileID(spec clientSpec) string {
	version := spec.versions[0]
	if spec.perPlatform && len(platforms) > 0 {
		return spec.slug + "-" + platforms[0].slug + "-v" + version
	}
	return spec.slug + "-v" + version
}

func allClientSpecs() []clientSpec {
	all := make([]clientSpec, 0, len(agentClients)+len(sdkClients)+len(appClients)+len(browserClients))
	all = append(all, agentClients...)
	all = append(all, sdkClients...)
	all = append(all, appClients...)
	all = append(all, browserClients...)
	return all
}

func buildProfiles(spec clientSpec) {
	for _, version := range spec.versions {
		if spec.perPlatform {
			for _, platform := range platforms {
				addProfile(spec, version, platform)
			}
			continue
		}
		addProfile(spec, version, platformSpec{})
	}
}

func addProfile(spec clientSpec, version string, platform platformSpec) {
	id := spec.slug + "-v" + version
	name := spec.name + " " + version
	if platform.slug != "" {
		id = spec.slug + "-" + platform.slug + "-v" + version
		name = spec.name + " " + version + " (" + platform.os + ")"
	}
	if _, exists := profileByID[id]; exists {
		return
	}
	headers := map[string]string{
		"User-Agent": renderTemplate(spec.template, version, platform),
	}
	if spec.extra != nil {
		for name, value := range spec.extra(version, platform) {
			headers[name] = value
		}
	}
	profile := Profile{ID: id, Name: name, Category: spec.category, Headers: headers}
	profileByID[id] = profile
	profileList = append(profileList, profile)
}

func renderTemplate(template, version string, platform platformSpec) string {
	replacer := strings.NewReplacer(
		"{version}", version,
		"{platform}", platform.ua,
		"{os}", platform.os,
		"{arch}", platform.arch,
	)
	return replacer.Replace(template)
}

func stainless(lang, runtime, runtimeVersion string) func(string, platformSpec) map[string]string {
	return func(version string, platform platformSpec) map[string]string {
		headers := map[string]string{
			"X-Stainless-Lang":            lang,
			"X-Stainless-Package-Version": version,
			"X-Stainless-Runtime":         runtime,
			"X-Stainless-Runtime-Version": runtimeVersion,
		}
		if platform.os != "" {
			headers["X-Stainless-OS"] = platform.os
			headers["X-Stainless-Arch"] = platform.arch
		}
		return headers
	}
}

// All returns every preset in stable catalog order.
func All() []Profile {
	out := make([]Profile, len(profileList))
	copy(out, profileList)
	return out
}

// Summaries returns the short-named selectable catalog entries without header
// values.
func Summaries() []Summary {
	out := make([]Summary, 0, len(summaryList)+1)
	out = append(out, Summary{ID: CustomProfileID, Name: "Custom (User-Agent & headers)", Category: "Custom"})
	out = append(out, summaryList...)
	return out
}

// Get returns one preset by id.
func Get(id string) (Profile, bool) {
	profile, ok := profileByID[strings.TrimSpace(id)]
	return profile, ok
}

// HeadersFor returns a copy of the preset headers. An empty id or the custom
// id returns no preset headers.
func HeadersFor(id string) (map[string]string, error) {
	id = strings.TrimSpace(id)
	if id == "" || id == CustomProfileID {
		return nil, nil
	}
	profile, ok := profileByID[id]
	if !ok {
		return nil, fmt.Errorf("unknown client profile: %s", id)
	}
	headers := make(map[string]string, len(profile.Headers))
	for name, value := range profile.Headers {
		headers[name] = value
	}
	return headers, nil
}

func validateCustomHeaders(custom map[string]string) error {
	if len(custom) > maxCustomHeaders {
		return fmt.Errorf("client_headers supports at most %d headers", maxCustomHeaders)
	}
	totalBytes := 0
	for name, value := range custom {
		name = strings.TrimSpace(name)
		if name == "" || len(name) > maxHeaderNameLength || !headerNameExpr.MatchString(name) {
			return fmt.Errorf("invalid client_headers name: %q", name)
		}
		lower := strings.ToLower(name)
		if _, forbidden := forbiddenHeaderNames[lower]; forbidden {
			return fmt.Errorf("client_headers may not set %s", name)
		}
		if len(value) > maxHeaderValueLength {
			return fmt.Errorf("client_headers value for %s exceeds %d bytes", name, maxHeaderValueLength)
		}
		if strings.ContainsAny(value, "\r\n\x00") {
			return fmt.Errorf("client_headers value for %s contains invalid characters", name)
		}
		totalBytes += len(name) + len(value)
	}
	if totalBytes > maxCustomHeadersBytes {
		return fmt.Errorf("client_headers exceeds %d bytes", maxCustomHeadersBytes)
	}
	return nil
}

// Validate checks a channel's client profile id and custom headers at save
// time. Header values may contain {client_header:Name} placeholders, which are
// resolved per request.
func Validate(id string, custom map[string]string) error {
	ids := []string{}
	if strings.TrimSpace(id) != "" {
		ids = append(ids, id)
	}
	return ValidateProfiles(ids, custom)
}

// ValidateProfiles validates an ordered multi-select list of client profile
// ids and the channel's custom headers.
func ValidateProfiles(ids []string, custom map[string]string) error {
	if len(ids) > maxClientProfiles {
		return fmt.Errorf("client_profiles supports at most %d profiles", maxClientProfiles)
	}
	for _, raw := range ids {
		id := strings.TrimSpace(raw)
		if id == "" || id == CustomProfileID {
			continue
		}
		if len(id) > maxProfileIDLength || !profileIDExpr.MatchString(id) {
			return fmt.Errorf("invalid client_profile: %s", id)
		}
		if _, ok := profileByID[id]; !ok {
			return fmt.Errorf("unknown client_profile: %s", id)
		}
	}
	return validateCustomHeaders(custom)
}

// Apply writes preset headers followed by custom headers into header. Custom
// values win over preset values. resolve resolves placeholders in custom
// values; returning include=false skips the header for the current request.
func Apply(id string, custom map[string]string, header http.Header, resolve func(string) (string, bool, error)) error {
	ids := []string{}
	if strings.TrimSpace(id) != "" {
		ids = append(ids, id)
	}
	return ApplyProfiles(ids, custom, header, resolve)
}

// ApplyProfiles writes each selected profile's preset headers in order and
// then the custom headers, so custom values have the final word.
func ApplyProfiles(ids []string, custom map[string]string, header http.Header, resolve func(string) (string, bool, error)) error {
	if header == nil {
		return nil
	}
	for _, raw := range ids {
		preset, err := HeadersFor(raw)
		if err != nil {
			return err
		}
		for name, value := range preset {
			header.Set(name, value)
		}
	}
	for name, value := range custom {
		name = strings.TrimSpace(name)
		if name == "" {
			continue
		}
		resolved := value
		include := true
		if resolve != nil {
			var err error
			resolved, include, err = resolve(value)
			if err != nil {
				return err
			}
		}
		if include {
			header.Set(name, resolved)
		}
	}
	return nil
}
