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
// Gmail accepts every recipient at RCPT TO, so a positive SMTP answer proves
// the address is syntactically valid and the domain accepts mail; it does not
// prove that the individual mailbox exists. Only clear rejections (invalid
// syntax, missing MX records or an explicit unreachable verdict) block a send.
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
