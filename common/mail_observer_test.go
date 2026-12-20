package common

import (
	"context"
	"errors"
	"fmt"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func captureMailEvents(t *testing.T) *[]MailDeliveryEvent {
	t.Helper()
	var events []MailDeliveryEvent
	SetMailDeliveryObserver(func(event MailDeliveryEvent) { events = append(events, event) })
	t.Cleanup(func() { SetMailDeliveryObserver(nil) })
	return &events
}

func TestSendEmailKindReportsMetadataWithoutMessageBody(t *testing.T) {
	events := captureMailEvents(t)
	server := newFakeSMTPServer(t)
	defer server.close()
	withSMTPSettings(t)
	SMTPServer, SMTPPort = server.host, server.port
	SMTPSSLEnabled, SMTPStartTLSEnabled, SMTPInsecureSkipVerify = false, false, true
	SMTPAccount, SMTPFrom, SMTPToken = "sender@example.com", "sender@example.com", "secret"
	SystemName = "New API"

	const code = "verification-code-918273"
	err := SendEmailKind("verification", "203.0.113.9", 42, "Verify your email", "receiver@example.com", "<p>"+code+"</p>")
	require.NoError(t, err)

	require.Len(t, *events, 1)
	event := (*events)[0]
	assert.Equal(t, "verification", event.Kind)
	assert.Equal(t, "receiver@example.com", event.Recipient)
	assert.Equal(t, 42, event.UserID)
	assert.Equal(t, "203.0.113.9", event.IP)
	assert.True(t, event.Success)
	assert.Empty(t, event.ErrorClass)
	assert.NotContains(t, fmt.Sprintf("%+v", event), code, "the observer must never receive the mail body")
}

func TestSendEmailKindReportsNotConfiguredFailure(t *testing.T) {
	events := captureMailEvents(t)
	withSMTPSettings(t)
	SMTPServer, SMTPAccount, SMTPFrom, SMTPToken = "", "", "", ""

	err := SendEmailKind("password_reset", "198.51.100.7", 9, "Reset", "receiver@example.com", "<p>token-secret</p>")
	require.Error(t, err)
	require.Len(t, *events, 1)
	event := (*events)[0]
	assert.Equal(t, "password_reset", event.Kind)
	assert.Equal(t, 9, event.UserID)
	assert.False(t, event.Success)
	assert.Equal(t, "not_configured", event.ErrorClass)
}

func TestMailErrorClassNeverEchoesRawServerReply(t *testing.T) {
	assert.Equal(t, "not_configured", mailErrorClass(errors.New("SMTP 服务器未配置")))
	assert.Equal(t, "timeout", mailErrorClass(context.DeadlineExceeded))
	assert.Equal(t, "auth_failed", mailErrorClass(errors.New("535 5.7.8 Authentication failed for account@example.com")))
	assert.Equal(t, "recipient_rejected", mailErrorClass(errors.New("550 5.1.1 <victim@example.com>: Recipient address rejected")))
	assert.Equal(t, "connection_refused", mailErrorClass(errors.New("dial tcp 127.0.0.1:25: connect: connection refused")))
	assert.Equal(t, "", mailErrorClass(nil))
}

func TestNormalizeMailKindRejectsInjectedKindText(t *testing.T) {
	assert.Equal(t, "ticket_replied", normalizeMailKind(" Ticket_Replied "))
	assert.Equal(t, "generic", normalizeMailKind(""))
	assert.Equal(t, "quota", normalizeMailKind("quota\nforged log line"))
}

func TestSendEmailKindBlocksRejectedGmailRecipientBeforeSMTP(t *testing.T) {
	events := captureMailEvents(t)
	withGmailVerifier(t, true, func(string) (bool, string) {
		return false, "server reported the recipient as unreachable"
	})
	server := newFakeSMTPServer(t)
	defer server.close()
	withSMTPSettings(t)
	SMTPServer, SMTPPort = server.host, server.port
	SMTPSSLEnabled, SMTPStartTLSEnabled, SMTPInsecureSkipVerify = false, false, true
	SMTPAccount, SMTPFrom, SMTPToken = "sender@example.com", "sender@example.com", "secret"
	SystemName = "New API"

	err := SendEmailKind("verification", "", 0, "Verify", "someone@gmail.com", "<p>123456</p>")
	require.ErrorIs(t, err, ErrRecipientUnverified)

	require.Len(t, *events, 1)
	assert.False(t, (*events)[0].Success)
	assert.Equal(t, "recipient_unverified", (*events)[0].ErrorClass)
	select {
	case message := <-server.messages:
		t.Fatalf("a rejected recipient must never reach the SMTP server, got %q", message)
	default:
	}
}
