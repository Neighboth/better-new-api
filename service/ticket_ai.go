package service

import (
	"bytes"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/setting/operation_setting"
)

const InternalLiveSupportHeader = "X-Internal-Live-Support"

// SignInternalLiveSupportHeader creates a short-lived HMAC token proving the
// request originated from the in-process Live Support AI assistant so the relay
// executes completely free of charge without deducting any user/token quota.
func SignInternalLiveSupportHeader(now time.Time) string {
	ts := strconv.FormatInt(now.Unix(), 10)
	secret := strings.TrimSpace(common.CryptoSecret)
	if secret == "" {
		secret = common.SessionSecret
	}
	mac := hmac.New(sha256.New, []byte(secret+":internal_live_support"))
	mac.Write([]byte(ts))
	return ts + ":" + hex.EncodeToString(mac.Sum(nil))
}

// VerifyInternalLiveSupportHeader validates the signed internal header.
func VerifyInternalLiveSupportHeader(headerVal string) bool {
	parts := strings.SplitN(strings.TrimSpace(headerVal), ":", 2)
	if len(parts) != 2 {
		return false
	}
	ts, err := strconv.ParseInt(parts[0], 10, 64)
	if err != nil {
		return false
	}
	diff := time.Now().Unix() - ts
	if diff < -60 || diff > 180 {
		return false
	}
	secret := strings.TrimSpace(common.CryptoSecret)
	if secret == "" {
		secret = common.SessionSecret
	}
	mac := hmac.New(sha256.New, []byte(secret+":internal_live_support"))
	mac.Write([]byte(parts[0]))
	expected := hex.EncodeToString(mac.Sum(nil))
	return hmac.Equal([]byte(parts[1]), []byte(expected))
}

const liveSupportMaxToolCallsPerMessage = 30

type aiToolCall struct {
	ID       string `json:"id"`
	Type     string `json:"type"`
	Function struct {
		Name      string `json:"name"`
		Arguments string `json:"arguments"`
	} `json:"function"`
}

type aiMessage struct {
	Role       string       `json:"role"`
	Content    any          `json:"content"`
	ToolCalls  []aiToolCall `json:"tool_calls,omitempty"`
	ToolCallID string       `json:"tool_call_id,omitempty"`
}

type ticketAIAttachment struct {
	Filename string `json:"filename"`
	URL      string `json:"url"`
	MimeType string `json:"mime_type"`
	Kind     string `json:"kind"`
}

func buildTicketAIMessageContent(text string, rawAttachments string) any {
	if strings.TrimSpace(rawAttachments) == "" {
		return text
	}
	var atts []ticketAIAttachment
	if err := common.UnmarshalJsonStr(rawAttachments, &atts); err != nil || len(atts) == 0 {
		return text
	}
	var parts []map[string]any
	if strings.TrimSpace(text) != "" {
		parts = append(parts, map[string]any{
			"type": "text",
			"text": text,
		})
	}
	baseDir, _ := filepath.Abs("uploads/ticket_medias")
	imageCount := 0
	for _, att := range atts {
		if imageCount >= 4 {
			break
		}
		isImg := att.Kind == "image" || strings.HasPrefix(strings.ToLower(att.MimeType), "image/")
		if !isImg {
			continue
		}
		// Extract filename from URL like /api/ticket/media/<ticketId>/<file> or /uploads/ticket_medias/...
		idx := strings.Index(att.URL, "/api/ticket/media/")
		var relPath string
		if idx >= 0 {
			relPath = strings.TrimPrefix(att.URL[idx:], "/api/ticket/media/")
			if q := strings.IndexByte(relPath, '?'); q >= 0 {
				relPath = relPath[:q]
			}
		} else if idx2 := strings.Index(att.URL, "ticket_medias/"); idx2 >= 0 {
			relPath = strings.TrimPrefix(att.URL[idx2:], "ticket_medias/")
			if q := strings.IndexByte(relPath, '?'); q >= 0 {
				relPath = relPath[:q]
			}
		}
		if relPath == "" {
			continue
		}
		absPath, err := filepath.Abs(filepath.Join(baseDir, filepath.FromSlash(relPath)))
		if err != nil || !strings.HasPrefix(absPath, baseDir+string(filepath.Separator)) {
			continue
		}
		info, err := os.Stat(absPath)
		if err != nil || info.IsDir() || info.Size() == 0 || info.Size() > 6*1024*1024 {
			continue
		}
		data, err := os.ReadFile(absPath)
		if err != nil {
			continue
		}
		mimeType := strings.TrimSpace(att.MimeType)
		if !strings.HasPrefix(strings.ToLower(mimeType), "image/") {
			mimeType = http.DetectContentType(data)
		}
		if !strings.HasPrefix(strings.ToLower(mimeType), "image/") {
			continue
		}
		dataURI := fmt.Sprintf("data:%s;base64,%s", mimeType, base64.StdEncoding.EncodeToString(data))
		parts = append(parts, map[string]any{
			"type": "image_url",
			"image_url": map[string]any{
				"url": dataURI,
			},
		})
		imageCount++
	}
	if imageCount == 0 {
		return text
	}
	if strings.TrimSpace(text) == "" {
		parts = append([]map[string]any{{
			"type": "text",
			"text": "The user attached an image. Please inspect it carefully and help them.",
		}}, parts...)
	}
	return parts
}

type aiRequest struct {
	Model    string           `json:"model"`
	Messages []aiMessage      `json:"messages"`
	Stream   bool             `json:"stream"`
	Tools    []ToolDefinition `json:"tools,omitempty"`
}

var thinkTagRe = regexp.MustCompile(`(?is)<think>.*?</think>|<think>.*$`)

func stripThinkTags(content string) string {
	return strings.TrimSpace(thinkTagRe.ReplaceAllString(content, ""))
}

// StartTicketAssistant makes the decision at message acceptance, before a later
// settings change could enable the assistant for a previously disabled ticket.
func StartTicketAssistant(ticketId int) {
	setting := *operation_setting.GetTicketSetting()
	if !setting.AiAssistantEnabled || setting.AiAssistantModel == "" {
		return
	}
	go invokeTicketAssistant(ticketId, setting)
}

func invokeTicketAssistant(ticketId int, setting operation_setting.TicketSetting) {
	GlobalTicketHub.SetTicketTyping(ticketId, true)
	defer GlobalTicketHub.SetTicketTyping(ticketId, false)

	ticket, _ := model.GetTicketById(ticketId)
	messages, err := model.GetTicketMessages(ticketId)
	if err != nil || len(messages) == 0 {
		return
	}

	// Build chat history
	var chatMessages []aiMessage
	systemPrompt := setting.AiAssistantSystemPrompt
	if note := LiveSupportToolPrompt(ticket); note != "" {
		systemPrompt = strings.TrimSpace(systemPrompt) + "\n\n" + note
	}
	chatMessages = append(chatMessages, aiMessage{
		Role:    "system",
		Content: systemPrompt,
	})

	for _, m := range messages {
		role := "user"
		var content any = m.Content
		if m.IsAdmin {
			role = "assistant"
		} else {
			content = buildTicketAIMessageContent(m.Content, m.Attachments)
		}
		chatMessages = append(chatMessages, aiMessage{
			Role:    role,
			Content: content,
		})
	}

	tools := GetLiveSupportTools(ticket)

	port := os.Getenv("PORT")
	if port == "" && common.Port != nil {
		port = strconv.Itoa(*common.Port)
	}
	if port == "" {
		port = "3000"
	}
	url := fmt.Sprintf("http://127.0.0.1:%s/v1/chat/completions", port)

	// Internal Live Support AI calls always authenticate via a signed loopback
	// header so they never deduct quota or money from any user (logged-in or guest).
	client := &http.Client{Timeout: 90 * time.Second}
	var replyContent string
	totalToolCalls := 0

	for turn := 0; turn < liveSupportMaxToolCallsPerMessage+1; turn++ {
		GlobalTicketHub.SetTicketTyping(ticketId, true)
		activeTools := tools
		if totalToolCalls >= liveSupportMaxToolCallsPerMessage {
			activeTools = nil
			chatMessages = append(chatMessages, aiMessage{
				Role:    "system",
				Content: "Tool call budget reached (30 calls). Synthesize all gathered facts now and write a clear, accurate final reply to the user.",
			})
		}

		reqBody := aiRequest{
			Model:    setting.AiAssistantModel,
			Messages: chatMessages,
			Stream:   false,
			Tools:    activeTools,
		}

		jsonBody, err := common.Marshal(reqBody)
		if err != nil {
			common.SysError("failed to marshal AI request: " + err.Error())
			return
		}

		req, err := http.NewRequest("POST", url, bytes.NewBuffer(jsonBody))
		if err != nil {
			common.SysError("failed to create AI request: " + err.Error())
			return
		}

		req.Header.Set("Content-Type", "application/json")
		req.Header.Set(InternalLiveSupportHeader, SignInternalLiveSupportHeader(time.Now()))

		resp, err := client.Do(req)
		if err != nil {
			common.SysError(fmt.Sprintf("ticket #%d: failed to call AI: %s", ticketId, err.Error()))
			return
		}

		if resp.StatusCode != http.StatusOK {
			resp.Body.Close()
			common.SysError(fmt.Sprintf("ticket #%d: AI returned status %d for model %s", ticketId, resp.StatusCode, setting.AiAssistantModel))
			return
		}

		var resData struct {
			Choices []struct {
				Message struct {
					Content   string       `json:"content"`
					ToolCalls []aiToolCall `json:"tool_calls"`
				} `json:"message"`
			} `json:"choices"`
		}

		if err := common.DecodeJson(resp.Body, &resData); err != nil {
			resp.Body.Close()
			common.SysError("failed to decode AI response: " + err.Error())
			return
		}
		resp.Body.Close()

		if len(resData.Choices) == 0 {
			common.SysError(fmt.Sprintf("ticket #%d: AI returned no choices for model %s", ticketId, setting.AiAssistantModel))
			return
		}

		choiceMsg := resData.Choices[0].Message
		if len(choiceMsg.ToolCalls) == 0 {
			replyContent = choiceMsg.Content
			break
		}

		// Tool calls returned by model
		chatMessages = append(chatMessages, aiMessage{
			Role:      "assistant",
			Content:   choiceMsg.Content,
			ToolCalls: choiceMsg.ToolCalls,
		})

		for _, tc := range choiceMsg.ToolCalls {
			if totalToolCalls >= liveSupportMaxToolCallsPerMessage {
				chatMessages = append(chatMessages, aiMessage{
					Role:       "tool",
					Content:    "Tool call limit (30) reached for this message.",
					ToolCallID: tc.ID,
				})
				continue
			}
			totalToolCalls++
			GlobalTicketHub.SetTicketActivity(ticketId, LiveSupportToolActivityLabel(tc.Function.Name))
			toolResult := ExecuteLiveSupportTool(ticket, tc.Function.Name, tc.Function.Arguments)
			chatMessages = append(chatMessages, aiMessage{
				Role:       "tool",
				Content:    toolResult,
				ToolCallID: tc.ID,
			})
		}
		GlobalTicketHub.SetTicketActivity(ticketId, "Drafting reply...")
	}

	replyContent = stripThinkTags(replyContent)
	if replyContent == "" {
		return
	}

	// Add AI reply to ticket (acting as admin)
	msg, err := model.AddAITicketMessage(ticketId, setting.AiAssistantModel, replyContent)
	if err != nil {
		common.SysError("failed to add AI message: " + err.Error())
		return
	}

	GlobalTicketHub.BroadcastToTicket(ticketId, "new_message", msg)
}
