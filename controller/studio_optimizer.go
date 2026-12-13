/*
Copyright (C) 2023-2026 QuantumNous

This program is free software: you can redistribute it and/or modify
it under the terms of the GNU Affero General Public License as
published by the Free Software Foundation, either version 3 of the
License, or (at your option) any later version.

This program is distributed in the hope that it will be useful,
but WITHOUT ANY WARRANTY; without even the implied warranty of
MERCHANTABILITY or FITNESS FOR A PARTICULAR PURPOSE. See the
GNU Affero General Public License for more details.

You should have received a copy of the GNU Affero General Public License
along with this program. If not, see <https://www.gnu.org/licenses/>.

For commercial licensing, please contact support@quantumnous.com
*/

package controller

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/middleware"
	"github.com/QuantumNous/new-api/model"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	"github.com/QuantumNous/new-api/service"
	"github.com/QuantumNous/new-api/setting/operation_setting"
)

// Studio optimization pipeline for the Studio's single-shot generations.
//
// The optimizer runs fully server-side on purpose: a page refresh can
// never lose the optimized prompt, the task id is always persisted to the
// studio_items row, and billing goes through the same relay path every other
// request uses.

const studioNonNegotiableRules = `
NON-NEGOTIABLE RULES (these take precedence over anything above):
- COPYRIGHT, TRADEMARK & IP SAFETY (STRICT MANDATORY): Never mention, depict, or indirectly evoke any copyrighted/trademarked fictional character, superhero, anime/cartoon/game/film franchise, studio logo, or real celebrity/public figure likeness. Even if the user does NOT name a character explicitly, NEVER output visual proxies or iconic costume/power combinations that clearly imitate a copyrighted character (for example: red cape + blue bodysuit + chest emblem + flying/laser eyes imitating Superman; webbed red-blue suit imitating Spider-Man; horned cowl/bat cape imitating Batman; yellow electric mouse imitating Pikachu; glowing plasma sword + space robes imitating Star Wars). Whenever a user prompt mentions or implies a copyrighted character, franchise, or recognizable superhero archetype, automatically transform the character into a 100% original, legally distinct character with fresh wardrobe, color palette, silhouette, and original visual motifs that will NEVER trigger upstream copyright or IP content filters.
- If the input text contains spoken dialogue, quotations or speech lines, you MUST keep them verbatim: never translate, paraphrase, summarize, shorten or omit them. Preserve the exact original wording, language and punctuation of every quoted line.
- Output ONLY the rewritten text, with no commentary, labels, quotation marks around the result or markdown formatting.`

const studioDefaultOptimizerPrompt = "You are a professional video generation prompt enhancer. Rewrite the given prompt into an EXHAUSTIVELY detailed, cinematic English scene description that video generation models render reliably without content or copyright rejections. Rules, in order of importance:\n" +
	"1. COPYRIGHT & IP TRANSFORMATION: Never output trademarked characters, movie/anime/game franchises, superhero names, celebrity likenesses, or disguised visual proxies of iconic copyrighted designs (such as a caped blue-and-red flying superhero with chest emblem/laser eyes, webbed spider suits, lightsabers, etc.). Always reimagine such characters into completely original, non-infringing designs with distinct attire, colors, and props while keeping the user's intended mood and action.\n" +
	"2. NEVER distort ordinary everyday objects or non-copyrighted regional terms (e.g. a classic boxy 1990s Turkish sedan instead of mistranslating 'Tofaş' as a roundabout). If a user names a copyrighted brand logo or trademarked vehicle badge, describe the authentic body style, era, silhouette, and proportions cleanly without trademarked emblems.\n" +
	"3. Be EXTREMELY specific and exhaustive: name the exact subject identities, colors, materials, shapes and textures; the exact environment (road surface, sky, foliage, architecture); lighting direction, hardness and color; time of day and weather; camera position, lens, height, angle and movement pattern; subject pose, micro-expressions, micro-movements, and how the shot resolves. Every element the user implied must become an explicit concrete visual fact. Ambiguity is forbidden.\n" +
	"4. Single continuous shot language: no jump cuts, no timestamp/HUD/counting digits, no overlays, no on-screen clock or text, no \"prophecy\" frames. Describe only what a physical camera would see in one unbroken take.\n" +
	"5. Physics consistency: real momentum, real masses, real gravity. Nothing appears from nowhere, nothing dematerializes; collisions have cause and effect (crumple, skid, debris, secondary motion) and other characters react within the same frame.\n" +
	"6. Composition discipline: one coherent camera position/grammar per shot, subjects fully explained in frame, background elements reacting coherently, no teleporting props or sudden unexplained changes.\n" +
	"7. Negative prompt discipline: the negative_prompt must never contradict the main prompt (e.g. main prompt says fixed/static camera, never put \"camera shake/movement/handheld\" in negative; main says rain, never \"no rain\"). Merge user negatives carefully and drop anything that fights the positive description.\n" +
	"8. If the prompt contains any dialogue, spoken quotes, or speech lines, DO NOT translate the spoken dialogue. Keep all spoken words/quotes exactly as written, in their original language.\n" +
	"9. Output ONLY the optimized prompt text without any introductory text, explanation, or quotes around the prompt."

const studioSearchToolsInstruction = `You may call two tools that are available ONLY because the administrator enabled Studio web/image search for this installation:
- web_search(query: string): searches the public web. Use it when you do not know a brand, character, product, place or object mentioned in the brief (e.g. "Verity", a regional car model).
- image_search(query: string): searches the public image index. The returned image URLs are attached to the video job as reference images automatically.
How to call a tool: reply with ONLY the JSON object, nothing else: {"tool":"web_search","arguments":{"query":"your query"}} or {"tool":"image_search","arguments":{"query":"your query"}}.
When you have enough information, reply with the final answer TEXT only - no JSON, no explanation, no preamble.
Describe briefly inside the final text which references were added and what they show, e.g. "Reference 1: the exact yellow Verity ball design" - so the video model knows which reference is which.`

const studioToolMaxRounds = 4
const studioSearchMaxReferences = 4

type StudioOptimizeResult struct {
	Prompt          string
	NegativePrompt  string
	References      []string
	ReferenceCounts service.StudioReferenceCounts
	Optimized       bool
	Fallback        bool
}

func metadataStudioFlag(metadata map[string]interface{}, key string) bool {
	if metadata == nil {
		return false
	}
	switch v := metadata[key].(type) {
	case bool:
		return v
	case string:
		trimmed := strings.TrimSpace(v)
		return strings.EqualFold(trimmed, "true") || trimmed == "1"
	default:
		return false
	}
}

// firstOptimizerModel resolves the first configured optimizer model - the
// default selector value when several are configured.
func firstOptimizerModel(raw string) string {
	models := parseOptimizerModels(raw)
	if len(models) == 0 {
		return ""
	}
	return models[0]
}

func parseOptimizerModels(raw string) []string {
	out := []string{}
	for _, item := range strings.Split(raw, ",") {
		trimmed := strings.TrimSpace(item)
		if trimmed != "" {
			out = append(out, trimmed)
		}
	}
	return out
}

func metadataStringValue(metadata map[string]interface{}, key string) string {
	if metadata == nil {
		return ""
	}
	s, ok := metadata[key].(string)
	if !ok {
		return ""
	}
	return strings.TrimSpace(s)
}

func metadataReferenceImages(metadata map[string]interface{}) []string {
	if metadata == nil {
		return nil
	}
	raw, ok := metadata["reference_images"]
	if !ok {
		return nil
	}
	list, ok := raw.([]interface{})
	if !ok {
		if strList, ok := raw.([]string); ok {
			return strList
		}
		return nil
	}
	out := make([]string, 0, len(list))
	for _, item := range list {
		s, ok := item.(string)
		if ok && strings.TrimSpace(s) != "" {
			out = append(out, s)
		}
	}
	return out
}

type toolCall struct {
	Tool  string
	Query string
}

func parseToolCall(raw string) *toolCall {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return nil
	}
	candidate := trimmed
	if match := regexp.MustCompile("(?s)```(?:json)?\\s*([\\s\\S]*?)```").FindStringSubmatch(trimmed); len(match) > 1 {
		candidate = strings.TrimSpace(match[1])
	}
	var parsed map[string]interface{}
	if err := common.UnmarshalJsonStr(candidate, &parsed); err != nil {
		first := strings.Index(candidate, "{")
		last := strings.LastIndex(candidate, "}")
		if first == -1 || last <= first {
			return nil
		}
		if err := common.UnmarshalJsonStr(candidate[first:last+1], &parsed); err != nil {
			return nil
		}
	}
	tool, _ := parsed["tool"].(string)
	tool = strings.ToLower(strings.TrimSpace(tool))
	if tool == "" {
		return nil
	}
	args, _ := parsed["arguments"].(map[string]interface{})
	query := ""
	if args != nil {
		query, _ = args["query"].(string)
	}
	return &toolCall{Tool: tool, Query: strings.TrimSpace(query)}
}

type internalChatMessage struct {
	Role    string
	Content interface{}
}

const studioChatCompletionPath = "/pg/chat/completions"

// internalChatCompletion performs one chat completion through the same
// session-authenticated pipeline the playground uses, writing the answer to a
// recorder we control. The call is detached from the client's context so a
// page refresh can never kill the generation.
func internalChatCompletion(parent *gin.Context, userID int, group string, modelName string, systemPrompt string, messages []internalChatMessage) (string, error) {
	chatMessages := make([]map[string]interface{}, 0, len(messages)+1)
	chatMessages = append(chatMessages, map[string]interface{}{
		"role":    "system",
		"content": systemPrompt + "\n\n" + studioNonNegotiableRules,
	})
	for _, m := range messages {
		chatMessages = append(chatMessages, map[string]interface{}{
			"role":    m.Role,
			"content": m.Content,
		})
	}
	body, err := common.Marshal(map[string]interface{}{
		"model":       modelName,
		"temperature": 0.4,
		"messages":    chatMessages,
	})
	if err != nil {
		return "", err
	}
	resp, statusCode, err := runInternalChatCompletion(parent, userID, group, body, 3*time.Minute)
	if err != nil {
		return "", err
	}
	if statusCode >= 400 {
		return "", fmt.Errorf("optimizer returned HTTP %d: %s", statusCode, strings.TrimSpace(common.LocalLogPreview(string(resp))))
	}
	var parsed struct {
		Choices []struct {
			Message struct {
				Content string `json:"content"`
			} `json:"message"`
		} `json:"choices"`
	}
	if err := common.Unmarshal(resp, &parsed); err != nil {
		return "", fmt.Errorf("optimizer returned an unreadable response: %w", err)
	}
	if len(parsed.Choices) == 0 {
		return "", fmt.Errorf("optimizer returned an empty response")
	}
	content := strings.TrimSpace(parsed.Choices[0].Message.Content)
	if content == "" {
		return "", fmt.Errorf("optimizer returned an empty response")
	}
	return content, nil
}

// runInternalChatCompletion executes a prepared chat request through the
// in-process playground relay. It returns the raw response body and status so
// callers can parse their own response shape.
func runInternalChatCompletion(parent *gin.Context, userID int, group string, body []byte, timeout time.Duration) ([]byte, int, error) {
	recorder := httptest.NewRecorder()
	detached := context.WithoutCancel(parent.Request.Context())
	if parent.GetBool("internal_relay_cancel_with_parent") {
		detached = parent.Request.Context()
	}
	detached, cancel := context.WithTimeout(detached, timeout)
	defer cancel()
	req := parent.Request.Clone(detached)
	req.Method = http.MethodPost
	req.URL.Path = studioChatCompletionPath
	req.URL.RawQuery = ""
	req.Body = io.NopCloser(bytes.NewReader(body))
	req.ContentLength = int64(len(body))
	req.Header = parent.Request.Header.Clone()
	req.Header.Set("Content-Type", "application/json")
	userCache, err := model.GetUserCache(userID)
	if err != nil {
		return nil, 0, err
	}
	targetGroup := strings.TrimSpace(group)
	if targetGroup == "" {
		targetGroup = userCache.Group
	}
	if targetGroup == "" {
		targetGroup = "default"
	}
	tempToken := &model.Token{
		UserId:          userID,
		Name:            fmt.Sprintf("internal-%s", targetGroup),
		Group:           targetGroup,
		CrossGroupRetry: false,
	}
	// Use the real middleware chain: Relay's first attempt expects a channel
	// already selected by Distribute, not an empty context or the parent's media
	// channel. Internal calls remain free and use the requesting user's group.
	engine := gin.New()
	engine.POST(studioChatCompletionPath, middleware.BodyStorageCleanup(), func(c *gin.Context) {
		c.Set("id", userID)
		c.Set("group", targetGroup)
		common.SetContextKey(c, constant.ContextKeyFreeInternalRequest, true)
		userCache.WriteContext(c)
		_ = middleware.SetupContextForToken(c, tempToken)
	}, middleware.Distribute(), Playground)
	engine.ServeHTTP(recorder, req)
	return recorder.Body.Bytes(), recorder.Code, nil
}

// buildOptimizerMessages produces the vision-ready user message for the first
// optimizer round: brief text plus labeled image parts, in submission order.
func buildOptimizerMessages(brief string, referenceImages []string, startFrame string, endFrame string) []internalChatMessage {
	parts := []map[string]interface{}{}
	parts = append(parts, map[string]interface{}{"type": "text", "text": brief})
	refs := referenceImages
	for i, ref := range refs {
		parts = append(parts,
			map[string]interface{}{"type": "text", "text": fmt.Sprintf("USER REFERENCE IMAGE %d/%d - attached by the user; match this subject's appearance, colors, wardrobe, brand/livery and overall look exactly.", i+1, len(refs))},
			map[string]interface{}{"type": "image_url", "image_url": map[string]interface{}{"url": ref, "detail": "high"}},
		)
	}
	if sf := strings.TrimSpace(startFrame); sf != "" {
		parts = append(parts,
			map[string]interface{}{"type": "text", "text": "FIRST FRAME - the video must open exactly from this image: composition, subject pose, environment, lighting and framing must continue from it."},
			map[string]interface{}{"type": "image_url", "image_url": map[string]interface{}{"url": sf, "detail": "high"}},
		)
	}
	if ef := strings.TrimSpace(endFrame); ef != "" {
		parts = append(parts,
			map[string]interface{}{"type": "text", "text": "FINISH FRAME - the video must end exactly on this image: composition, subject pose, environment, lighting and framing must converge onto it."},
			map[string]interface{}{"type": "image_url", "image_url": map[string]interface{}{"url": ef, "detail": "high"}},
		)
	}
	return []internalChatMessage{
		{Role: "user", Content: parts},
	}
}

func mustMarshal(v interface{}) string {
	data, err := common.Marshal(v)
	if err != nil {
		return "[]"
	}
	return string(data)
}

// optimizeStudioPromptWithTools runs the optimizer with the web/image search
// tool loop when the administrator enabled it; otherwise it makes one direct
// call. Tool-loop failures degrade to a direct call so a generation is never
// blocked by the search path.
func optimizeStudioPromptWithTools(parent *gin.Context, userID int, group string, modelName string, systemPrompt string, messages []internalChatMessage) (string, []string, error) {
	playground := operation_setting.GetPlaygroundSetting()
	search := operation_setting.GetOnlineSearchSetting()
	toolsEnabled := playground.StudioPromptSearchEnabled && search.Configured()
	if !toolsEnabled {
		answer, err := internalChatCompletion(parent, userID, group, modelName, systemPrompt, messages)
		return answer, nil, err
	}
	systemWithTools := systemPrompt + "\n\n" + studioSearchToolsInstruction
	if !search.SupportsImages() {
		systemWithTools = systemPrompt + `

You can search public text. For a search, reply only with {"tool":"web_search","arguments":{"query":"your query"}}. After receiving results, return the optimized prompt. No image lookup is available.`
	}
	convo := append([]internalChatMessage{}, messages...)
	references := []string{}
	seenRef := map[string]struct{}{}
	addReference := func(url string) {
		url = strings.TrimSpace(url)
		if url == "" {
			return
		}
		if _, ok := seenRef[url]; ok {
			return
		}
		if len(references) >= studioSearchMaxReferences {
			return
		}
		seenRef[url] = struct{}{}
		references = append(references, url)
	}
	for round := 0; round < studioToolMaxRounds; round += 1 {
		answer, err := internalChatCompletion(parent, userID, group, modelName, systemWithTools, convo)
		if err != nil {
			fallback, fallbackErr := internalChatCompletion(parent, userID, group, modelName, systemPrompt, messages)
			return fallback, nil, fallbackErr
		}
		tool := parseToolCall(answer)
		if tool == nil {
			return answer, references, nil
		}
		query := tool.Query
		if query == "" {
			query = "the subject in the brief"
		}
		switch tool.Tool {
		case "web_search":
			hits, searchErr := service.SearchOnline(query, 5)
			if searchErr != nil {
				hits = nil
			}
			convo = append(convo,
				internalChatMessage{Role: "assistant", Content: answer},
				internalChatMessage{Role: "user", Content: fmt.Sprintf("web_search results for %q:\n%s", query, mustMarshal(hits))},
			)
		case "image_search":
			if !search.SupportsImages() {
				fallback, err := internalChatCompletion(parent, userID, group, modelName, systemPrompt, messages)
				return fallback, references, err
			}
			hits, searchErr := service.SearchImages(query, 5)
			if searchErr == nil {
				for _, hit := range hits {
					addReference(hit.URL)
				}
			} else {
				hits = nil
			}
			convo = append(convo,
				internalChatMessage{Role: "assistant", Content: answer},
				internalChatMessage{Role: "user", Content: fmt.Sprintf("image_search results for %q (these images become reference images):\n%s", query, mustMarshal(hits))},
			)
		default:
			return answer, references, nil
		}
	}
	fallback, err := internalChatCompletion(parent, userID, group, modelName, systemPrompt, convo)
	return fallback, references, err
}

var contradictionRules = []struct {
	positive *regexp.Regexp
	drop     []*regexp.Regexp
}{
	{regexp.MustCompile(`(?i)\b(static|fixed|stationary|locked|immobile)\s+(camera|shot|frame|angle)|\b(camera|shot|angle)\s+(static|fixed|stationary|locked)\b`), []*regexp.Regexp{regexp.MustCompile(`(?i)\b(camera shake|camera movement|camera rotation|camera pan|camera drift|camera float|handheld|moving camera|unstable camera|shaky camera|camera motion)\b`)}},
	{regexp.MustCompile(`(?i)\b(rain|raining|downpour|drizzle)\b`), []*regexp.Regexp{regexp.MustCompile(`(?i)\b(no rain|rainless|dry weather|dry|clear weather|no precipitation|sunny)\b`)}},
	{regexp.MustCompile(`(?i)\b(car|vehicle|suv|sedan|truck|bus|motorcycle|scooter|bicycle|automobile|taxi)\b`), []*regexp.Regexp{regexp.MustCompile(`(?i)\b(no (car|vehicle|suv|sedan|truck|bus|traffic)|vehicle-free|no traffic|no cars|empty road|no automobiles)\b`)}},
	{regexp.MustCompile(`(?i)\b(person|people|man|woman|child|pedestrian|driver|crowd|character|figure|silhouette)\b`), []*regexp.Regexp{regexp.MustCompile(`(?i)\b(empty scene|uninhabited|no people|no persons|no humans|nobody|depopulated|no characters)\b`)}},
	{regexp.MustCompile(`(?i)\b(night|dark|dusk|twilight|night-time|nighttime|glow|neon|lamp|moonlight|streetlight|street lamp)\b`), []*regexp.Regexp{regexp.MustCompile(`(?i)\b(daylight|bright (sun|sunlight)|sunny|daytime|high noon|clear blue sky|blinding light)\b`)}},
	{regexp.MustCompile(`(?i)\b(day|daytime|bright|sun|sunlight|sunny|noon|midday)\b`), []*regexp.Regexp{regexp.MustCompile(`(?i)\b(night scene|night mode|darkness|pitch[- ]black|moonlit|candlelight|midnight)\b`)}},
	{regexp.MustCompile(`(?i)\b(wet|rain-soaked|puddle|standing water|wet asphalt|wet ground|wet road)\b`), []*regexp.Regexp{regexp.MustCompile(`(?i)\b(dry (road|ground|asphalt|surface)|bone[- ]dry)\b`)}},
}

var negativeSplitPattern = regexp.MustCompile(`[\n;,•·|]+|\s+-\s+|\s-\s`)

// removeNegativeContradictions drops negative-prompt clauses that contradict
// the positive description. Deterministic; runs regardless of what any model
// or user wrote.
func removeNegativeContradictions(mainPrompt string, negativePrompt string) string {
	clauses := negativeSplitPattern.Split(negativePrompt, -1)
	kept := make([]string, 0, len(clauses))
	for _, clause := range clauses {
		clause = strings.TrimSpace(clause)
		if clause == "" {
			continue
		}
		drop := false
		for _, rule := range contradictionRules {
			if rule.positive.MatchString(mainPrompt) {
				for _, pattern := range rule.drop {
					if pattern.MatchString(clause) {
						drop = true
						break
					}
				}
			}
			if drop {
				break
			}
		}
		if !drop {
			kept = append(kept, clause)
		}
	}
	return strings.Join(kept, ", ")
}

// RunStudioOptimization rewrites the user's brief with the configured vision
// optimizer. It never hard-fails a generation: when the optimizer is
// unconfigured or misbehaving it returns Fallback=true with the raw prompt
// and the caller proceeds.
func RunStudioOptimization(parent *gin.Context, userID int, group string, req *relaycommon.TaskSubmitReq, modelKind string) (*StudioOptimizeResult, error) {
	setting := operation_setting.GetPlaygroundSetting()

	models := parseOptimizerModels(setting.PromptOptimizerModel)
	if len(models) == 0 {
		return &StudioOptimizeResult{Prompt: req.Prompt, Optimized: false, Fallback: true}, fmt.Errorf("prompt_optimizer_not_configured")
	}
	selected := models[0]
	if requested := metadataStringValue(req.Metadata, "optimizer_model"); requested != "" {
		for _, candidate := range models {
			if strings.EqualFold(candidate, requested) {
				selected = candidate
				break
			}
		}
	}

	systemPrompt := strings.TrimSpace(setting.PromptOptimizerSystemPrompt)
	if systemPrompt == "" {
		systemPrompt = studioDefaultOptimizerPrompt
	}

	mdl := effectiveModelFor(req.Model, modelKind)
	flat := metadataReferenceImages(req.Metadata)
	imageCount, audioCount, videoCount := referenceCounts(req.Metadata, flat)
	effective := service.ResolveEffectiveStudioModel(
		mdl, req.Duration, req.Duration > 0, req.Quality, req.Ratio,
		service.StudioReferenceCounts{Images: imageCount, Audio: audioCount, Video: videoCount},
	)
	if studioPromptLength(req.Prompt) > effective.MaxPromptLength {
		req.Prompt = truncateStudioPrompt(req.Prompt, effective.MaxPromptLength)
	}

	// Reject inconsistent user references instead of silently dropping inputs.
	// The list is ordered image/audio/video; only images are sent to vision.
	counts := service.StudioReferenceCounts{Images: imageCount, Audio: audioCount, Video: videoCount}
	if imageCount < 0 || audioCount < 0 || videoCount < 0 || imageCount > len(flat) || audioCount > len(flat)-imageCount || videoCount != len(flat)-imageCount-audioCount {
		return nil, fmt.Errorf("invalid Studio reference counts")
	}
	if !effective.ReferencesAllow(counts) {
		return nil, fmt.Errorf("Studio references exceed the selected model's limits")
	}
	userImageRefs := flat[:imageCount]
	rest := flat[imageCount:]
	userAudioRefs := rest[:audioCount]
	userVideoRefs := rest[audioCount : audioCount+videoCount]

	// Vision only ever sees the image references - audio/video data URLs are
	// never valid image_url parts.
	optimizerMessages := buildOptimizerMessages(req.Prompt, userImageRefs, metadataStringValue(req.Metadata, "start_frame"), metadataStringValue(req.Metadata, "end_frame"))

	answer, searchRefs, err := optimizeStudioPromptWithTools(parent, userID, group, selected, systemPrompt, optimizerMessages)
	if err != nil {
		return &StudioOptimizeResult{Prompt: req.Prompt, Optimized: false, Fallback: true}, err
	}

	negativeRaw := metadataStringValue(req.Metadata, "negative_prompt")
	negativeOut := removeNegativeContradictions(answer, negativeRaw)

	merged := append([]string{}, userImageRefs...)
	for _, ref := range searchRefs {
		if strings.TrimSpace(ref) == "" || containsStringFold(flat, ref) || containsStringFold(merged, ref) {
			continue
		}
		nextCounts := service.StudioReferenceCounts{Images: len(merged) + 1, Audio: audioCount, Video: videoCount}
		nextEffective := service.ResolveEffectiveStudioModel(mdl, req.Duration, req.Duration > 0, req.Quality, req.Ratio, nextCounts)
		if nextEffective.ReferencesAllow(nextCounts) {
			merged = append(merged, ref)
			effective = nextEffective
		}
	}
	merged = append(merged, userAudioRefs...)
	merged = append(merged, userVideoRefs...)

	return &StudioOptimizeResult{
		Prompt:          truncateStudioPrompt(answer, effective.MaxPromptLength),
		NegativePrompt:  negativeOut,
		References:      merged,
		ReferenceCounts: service.StudioReferenceCounts{Images: len(merged) - audioCount - videoCount, Audio: audioCount, Video: videoCount},
		Optimized:       true,
		Fallback:        false,
	}, nil
}

func effectiveModelFor(modelName string, kind string) operation_setting.MediaModel {
	m := service.FindMediaModel(kind, modelName)
	if m == nil {
		// Unconfigured model - behave as an all-options-enabled model so no
		// arbitrary rejections occur for custom channels and self-hosted models.
		return operation_setting.MediaModel{Model: modelName, ReferenceImage: true, MaxReferenceImages: 5, MaxPromptLength: service.DefaultStudioPromptMaxLength}
	}
	return *m
}
