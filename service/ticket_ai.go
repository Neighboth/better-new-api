package service

import (
	"bytes"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"net/http"
	"os"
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
	Content    string       `json:"content"`
	ToolCalls  []aiToolCall `json:"tool_calls,omitempty"`
	ToolCallID string       `json:"tool_call_id,omitempty"`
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

func InvokeAiAssistant(ticketId int) {
	setting := operation_setting.GetTicketSetting()
	if !setting.AiAssistantEnabled || setting.AiAssistantModel == "" {
		return
	}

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
		if m.IsAdmin {
			role = "assistant"
		}
		chatMessages = append(chatMessages, aiMessage{
			Role:    role,
			Content: m.Content,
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
	msg, err := model.AddTicketMessage(ticketId, 0, true, replyContent, "")
	if err != nil {
		common.SysError("failed to add AI message: " + err.Error())
		return
	}

	GlobalTicketHub.BroadcastToTicket(ticketId, "new_message", msg)
}
