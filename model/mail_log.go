package model

import (
	"fmt"
	"strings"

	"github.com/QuantumNous/new-api/common"
)

func init() {
	common.SetMailDeliveryObserver(RecordMailDelivery)
}

// RecordMailDelivery persists one outbound mail attempt in the usage logs.
// The log entry contains routing metadata only (mail kind, recipient, delivery
// status and a coarse error class). Bodies, verification codes, reset tokens
// and SMTP credentials never reach this function.
//
// The observer runs from every mail send path, including requests that target
// a deleted account; the log row keeps the original user id so the archived
// user detail page can still show the mail history.
func RecordMailDelivery(event common.MailDeliveryEvent) {
	if LOG_DB == nil {
		return
	}
	kind := strings.TrimSpace(event.Kind)
	if kind == "" {
		kind = "generic"
	}
	recipient := strings.TrimSpace(event.Recipient)
	userId := event.UserID
	username := ""
	if userId > 0 && DB != nil {
		// Unscoped includes archived accounts so a deleted user's mail history
		// keeps its username on the detail page.
		var lookup struct{ Username string }
		if err := DB.Unscoped().Model(&User{}).Select("username").Where("id = ?", userId).Take(&lookup).Error; err == nil {
			username = lookup.Username
		}
	}
	if userId <= 0 && recipient != "" {
		if user, err := GetUniqueUserByEmail(recipient); err == nil && user != nil {
			userId = user.Id
			username = user.Username
		}
	}
	if username == "" {
		if at := strings.Index(recipient, "@"); at > 0 {
			username = recipient[:at]
		}
	}
	status := "sent"
	if !event.Success {
		status = "failed"
	}
	content := fmt.Sprintf("Mail %s to %s: %s", kind, recipient, status)
	if event.ErrorClass != "" {
		content += " (" + event.ErrorClass + ")"
	}
	other := common.MapToJsonStr(map[string]interface{}{
		"mail": map[string]interface{}{
			"kind":        kind,
			"recipient":   recipient,
			"status":      status,
			"error_class": event.ErrorClass,
		},
	})
	log := &Log{
		UserId:    userId,
		Username:  username,
		CreatedAt: common.GetTimestamp(),
		Type:      LogTypeMail,
		Content:   content,
		Ip:        event.IP,
		Other:     other,
	}
	if err := createLog(log); err != nil {
		common.SysLog("failed to record mail log: " + err.Error())
	}
}
