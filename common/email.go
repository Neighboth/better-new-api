package common

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"net"
	"net/smtp"
	"net/textproto"
	"slices"
	"strings"
	"sync"
	"time"
)

var smtpOperationTimeout = 30 * time.Second
var smtpDialTimeout = 30 * time.Second

// mailDeliveryObserver receives one event per outbound mail attempt. The model
// layer registers it at startup, so common never imports model (no cycle).
var mailDeliveryObserver struct {
	sync.RWMutex
	fn func(MailDeliveryEvent)
}

// SetMailDeliveryObserver registers the sink for mail delivery events.
func SetMailDeliveryObserver(fn func(MailDeliveryEvent)) {
	mailDeliveryObserver.Lock()
	mailDeliveryObserver.fn = fn
	mailDeliveryObserver.Unlock()
}

func notifyMailDelivery(event MailDeliveryEvent) {
	mailDeliveryObserver.RLock()
	fn := mailDeliveryObserver.fn
	mailDeliveryObserver.RUnlock()
	if fn == nil {
		return
	}
	event.Kind = normalizeMailKind(event.Kind)
	event.Recipient = strings.TrimSpace(event.Recipient)
	if len(event.IP) > 64 {
		event.IP = event.IP[:64]
	}
	fn(event)
}

func normalizeMailKind(kind string) string {
	var builder strings.Builder
	for _, r := range strings.ToLower(strings.TrimSpace(kind)) {
		if !((r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') || r == '_' || r == '-') {
			break
		}
		builder.WriteRune(r)
		if builder.Len() >= 48 {
			break
		}
	}
	if builder.Len() == 0 {
		return "generic"
	}
	return builder.String()
}

// mailErrorClass reduces an SMTP/transport error to a safe token. The raw
// error text is never persisted because some servers echo addresses, account
// names or server banners in their replies.
func mailErrorClass(err error) string {
	if err == nil {
		return ""
	}
	text := strings.ToLower(err.Error())
	switch {
	case errors.Is(err, ErrRecipientUnverified):
		return "recipient_unverified"
	case strings.Contains(text, "not configured"), strings.Contains(text, "未配置"):
		return "not_configured"
	case strings.Contains(text, "receiver of the message is missing"):
		return "invalid_recipient"
	case errors.Is(err, context.DeadlineExceeded), strings.Contains(text, "timeout"), strings.Contains(text, "deadline exceeded"), strings.Contains(text, "i/o timeout"):
		return "timeout"
	case strings.Contains(text, "535"), strings.Contains(text, "authentication failed"), strings.Contains(text, "auth"):
		return "auth_failed"
	case strings.Contains(text, "tls"), strings.Contains(text, "x509"), strings.Contains(text, "certificate"):
		return "tls_failed"
	case strings.Contains(text, "550"):
		return "recipient_rejected"
	case strings.Contains(text, "551"), strings.Contains(text, "552"), strings.Contains(text, "553"), strings.Contains(text, "554"):
		return "message_rejected"
	case strings.Contains(text, "connection refused"):
		return "connection_refused"
	case strings.Contains(text, "no such host"):
		return "dns_failed"
	case strings.Contains(text, "reset by peer"), strings.Contains(text, "broken pipe"):
		return "connection_reset"
	case strings.Contains(text, "connection to the mail server is closed"):
		return "connection_closed"
	}
	var protoErr *textproto.Error
	if errors.As(err, &protoErr) {
		return fmt.Sprintf("smtp_%d", protoErr.Code)
	}
	var netErr net.Error
	if errors.As(err, &netErr) {
		return "network"
	}
	return "smtp_error"
}

func generateMessageID() (string, error) {
	split := strings.Split(SMTPFrom, "@")
	if len(split) < 2 {
		return "", fmt.Errorf("invalid SMTP account")
	}
	domain := strings.Split(SMTPFrom, "@")[1]
	return fmt.Sprintf("<%d.%s@%s>", time.Now().UnixNano(), GetRandomString(12), domain), nil
}

func shouldUseSMTPLoginAuth() bool {
	if SMTPForceAuthLogin {
		return true
	}
	return isOutlookServer(SMTPAccount) || slices.Contains(EmailLoginAuthServerList, SMTPServer)
}

func getSMTPAuth() smtp.Auth {
	return AutoSMTPAuth(SMTPAccount, SMTPToken)
}

func shouldAuthenticateSMTP() bool {
	return SMTPAccount != "" && SMTPToken != ""
}

func smtpTLSConfig() *tls.Config {
	return &tls.Config{
		ServerName:         SMTPServer,
		InsecureSkipVerify: SMTPInsecureSkipVerify, // #nosec G402 -- admin-controlled SMTP compatibility option.
	}
}

func newSMTPClient(addr string) (*smtp.Client, error) {
	client, _, err := openSMTPConnection(addr)
	return client, err
}

func openSMTPConnection(addr string) (*smtp.Client, net.Conn, error) {
	conn, err := (&net.Dialer{Timeout: smtpDialTimeout}).Dial("tcp", addr)
	if err != nil {
		return nil, nil, err
	}
	if err := conn.SetDeadline(time.Now().Add(smtpOperationTimeout)); err != nil {
		_ = conn.Close()
		return nil, nil, err
	}
	implicitTLS := SMTPSSLEnabled || (SMTPPort == 465 && !SMTPStartTLSEnabled)
	if implicitTLS {
		conn = tls.Client(conn, smtpTLSConfig())
	}
	client, err := smtp.NewClient(conn, SMTPServer)
	if err != nil {
		_ = conn.Close()
		return nil, nil, err
	}

	if SMTPStartTLSEnabled && !implicitTLS {
		startTLSSupported, _ := client.Extension("STARTTLS")
		if !startTLSSupported {
			_ = client.Close()
			return nil, nil, fmt.Errorf("SMTP server does not support STARTTLS")
		}
		if err := client.StartTLS(smtpTLSConfig()); err != nil {
			_ = client.Close()
			return nil, nil, err
		}
	}

	return client, conn, nil
}

// MailSender is a connection to the SMTP server of the installation.
//
// A campaign writes many messages to one connection: the providers rate limit
// the connections and not the messages, and every new connection of a burst is
// a reason for the provider to slow the sender down.
type MailSender struct {
	client     *smtp.Client
	conn       net.Conn
	sent       int
	maxPerConn int
}

// NewMailSender opens a connection to the SMTP server and authenticates.
func NewMailSender() (*MailSender, error) {
	if SMTPFrom == "" { // for compatibility
		SMTPFrom = SMTPAccount
	}
	if SMTPServer == "" && SMTPAccount == "" {
		return nil, fmt.Errorf("SMTP 服务器未配置")
	}
	addr := net.JoinHostPort(SMTPServer, fmt.Sprint(SMTPPort))
	client, conn, err := openSMTPConnection(addr)
	if err != nil {
		return nil, err
	}
	if shouldAuthenticateSMTP() {
		if err := client.Auth(getSMTPAuth()); err != nil {
			_ = client.Close()
			return nil, err
		}
	}
	return &MailSender{client: client, conn: conn, maxPerConn: 40}, nil
}

// Send writes one message. Every attempt is reported once to the delivery
// observer; the message body is never included in that event.
func (s *MailSender) Send(message MailMessage) (err error) {
	defer func() {
		notifyMailDelivery(MailDeliveryEvent{
			Kind:       message.Kind,
			Recipient:  message.To,
			UserID:     message.UserId,
			IP:         message.IP,
			Success:    err == nil,
			ErrorClass: mailErrorClass(err),
		})
	}()
	if err := VerifyGmailRecipient(message.To); err != nil {
		return err
	}
	body, err := BuildMailMessage(message)
	if err != nil {
		return err
	}
	if s.client == nil {
		return fmt.Errorf("the connection to the mail server is closed")
	}
	if s.conn != nil {
		if err := s.conn.SetDeadline(time.Now().Add(smtpOperationTimeout)); err != nil {
			return err
		}
	}
	from := SMTPFrom
	if from == "" {
		from = SMTPAccount
	}
	if err := s.client.Mail(from); err != nil {
		return err
	}
	if err := s.client.Rcpt(message.To); err != nil {
		return err
	}
	writer, err := s.client.Data()
	if err != nil {
		return err
	}
	if _, err := writer.Write(body); err != nil {
		_ = writer.Close()
		return err
	}
	if err := writer.Close(); err != nil {
		return err
	}
	s.sent++
	return nil
}

// Exhausted reports whether the connection carried as many messages as it
// should. The providers close a connection that lives too long, the campaign
// opens a new one then.
func (s *MailSender) Exhausted() bool {
	return s.maxPerConn > 0 && s.sent >= s.maxPerConn
}

// Close ends the session.
func (s *MailSender) Close() {
	if s.client == nil {
		return
	}
	if s.conn != nil {
		_ = s.conn.SetDeadline(time.Now().Add(2 * time.Second))
	}
	_ = s.client.Quit()
	_ = s.client.Close()
	s.client = nil
}

// SendEmail sends one message to one receiver with the generic mail kind.
func SendEmail(subject string, receiver string, content string) error {
	return SendEmailKind("generic", "", 0, subject, receiver, content)
}

// SendEmailKind sends one message and tags its delivery event with the mail
// type (verification, password_reset, ticket_replied, ...), the request IP and
// the related user id so the usage log can show every mail the site sends.
func SendEmailKind(kind string, ip string, userID int, subject string, receiver string, content string) error {
	sender, err := NewMailSender()
	if err != nil {
		notifyMailDelivery(MailDeliveryEvent{Kind: kind, Recipient: receiver, UserID: userID, IP: ip, Success: false, ErrorClass: mailErrorClass(err)})
		return err
	}
	defer sender.Close()
	return sender.Send(MailMessage{To: receiver, Subject: subject, HTML: content, Kind: kind, UserId: userID, IP: ip})
}

// SendMailMessage sends one message with the headers that the caller needs.
func SendMailMessage(message MailMessage) error {
	sender, err := NewMailSender()
	if err != nil {
		notifyMailDelivery(MailDeliveryEvent{Kind: message.Kind, Recipient: message.To, UserID: message.UserId, IP: message.IP, Success: false, ErrorClass: mailErrorClass(err)})
		return err
	}
	defer sender.Close()
	return sender.Send(message)
}
