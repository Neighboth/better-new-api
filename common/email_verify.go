package common

import (
	"errors"
	"strings"
	"time"

	emailverifier "github.com/AfterShip/email-verifier"
)

// ErrRecipientUnverified is returned when the optional check rejects the
// recipient. The caller must not retry the send with a different identity.
var ErrRecipientUnverified = errors.New("the recipient mailbox could not be verified")

// gmailRecipientVerifier is a test seam: unit tests never dial the network.
var gmailRecipientVerifier = verifyGmailMailbox

// VerifyGmailRecipient runs the optional email-verifier check for gmail.com
// recipients only. It never sends mail: the SMTP lookup stops at RCPT TO.
//
// Gmail rejects nonexistent mailboxes at RCPT TO, so an unreachable verdict
// blocks the send for that recipient; existing mailboxes pass and the message
// is delivered normally. A positive answer proves the domain accepted the
// recipient for this connection, not permanent mailbox existence. When the
// check cannot run (blocked port 25, DNS hiccup), the message is still sent
// and the reason is logged.
func VerifyGmailRecipient(email string) error {
	if !EmailGmailVerifierEnabled {
		return nil
	}
	at := strings.LastIndex(email, "@")
	if at < 0 || !strings.EqualFold(strings.TrimSpace(email[at+1:]), "gmail.com") {
		return nil
	}
	accepted, detail := gmailRecipientVerifier(email)
	if accepted {
		return nil
	}
	SysLog("gmail recipient check rejected a message" + detailSuffix(detail))
	return ErrRecipientUnverified
}

func detailSuffix(detail string) string {
	detail = strings.TrimSpace(detail)
	if detail == "" {
		return ""
	}
	return " (" + detail + ")"
}

func verifyGmailMailbox(email string) (bool, string) {
	verifier := emailverifier.NewVerifier().
		EnableSMTPCheck().
		ConnectTimeout(4 * time.Second).
		OperationTimeout(6 * time.Second)
	if sender := strings.TrimSpace(SMTPFrom); sender != "" {
		verifier = verifier.FromEmail(sender)
		if at := strings.LastIndex(sender, "@"); at >= 0 && at+1 < len(sender) {
			verifier = verifier.HelloName(sender[at+1:])
		}
	}
	result, err := verifier.Verify(email)
	if err != nil {
		// A blocked port 25 or DNS hiccup is not proof that the mailbox is
		// invalid; keep the message deliverable and record the reason.
		return true, "verifier unavailable: " + err.Error()
	}
	if !result.Syntax.Valid {
		return false, "invalid address syntax"
	}
	if !result.HasMxRecords {
		return false, "domain has no MX records"
	}
	if strings.EqualFold(result.Reachable, "no") {
		return false, "server reported the recipient as unreachable"
	}
	return true, ""
}
