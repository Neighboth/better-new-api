package model

import (
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// seedMailRecipientFixture creates users covering every account state that the
// administrator's mail must treat differently.
func seedMailRecipientFixture(t *testing.T) {
	t.Helper()
	truncateTables(t)
	users := []User{
		{Id: 1, Username: "enabled", Email: "enabled@example.test", Status: common.UserStatusEnabled, Role: common.RoleCommonUser, Group: "default", AffCode: "mail-aff-1"},
		{Id: 2, Username: "disabled", Email: "disabled@example.test", Status: common.UserStatusDisabled, Role: common.RoleCommonUser, Group: "default", AffCode: "mail-aff-2"},
		{Id: 3, Username: "suspended", Email: "suspended@example.test", Status: common.UserStatusSuspended, Role: common.RoleCommonUser, Group: "default", AffCode: "mail-aff-3"},
		{Id: 4, Username: "banned", Email: "banned@example.test", Status: common.UserStatusBanned, Role: common.RoleCommonUser, Group: "default", AffCode: "mail-aff-4"},
		{Id: 5, Username: "deleted", Email: "deleted@example.test", Status: common.UserStatusEnabled, Role: common.RoleCommonUser, Group: "default", AffCode: "mail-aff-5"},
		{Id: 6, Username: "no-email", Email: "", Status: common.UserStatusEnabled, Role: common.RoleCommonUser, Group: "default", AffCode: "mail-aff-6"},
		{Id: 7, Username: "opted-out", Email: "opted-out@example.test", Status: common.UserStatusEnabled, Role: common.RoleCommonUser, Group: "default", AffCode: "mail-aff-7", Setting: `{"marketing_email_opt_out":true}`},
		{Id: 8, Username: "marketing", Email: "marketing@example.test", Status: common.UserStatusEnabled, Role: common.RoleCommonUser, Group: "default", AffCode: "mail-aff-8"},
	}
	for index := range users {
		user := &users[index]
		require.NoError(t, DB.Create(user).Error)
		if user.Id == 5 {
			require.NoError(t, DB.Delete(user).Error)
		}
	}
}

func recipientIds(recipients []MailRecipient) []int {
	ids := make([]int, 0, len(recipients))
	for _, recipient := range recipients {
		ids = append(ids, recipient.Id)
	}
	return ids
}

func TestMailRecipientQueriesExcludeDisabledSuspendedBannedAndDeletedAccounts(t *testing.T) {
	seedMailRecipientFixture(t)

	listed, err := SearchMailRecipients("", 50, 0)
	require.NoError(t, err)
	assert.Equal(t, []int{1, 7, 8}, recipientIds(listed))

	byId, err := MailRecipientsByIds([]int{1, 2, 3, 4, 5, 6, 7, 8})
	require.NoError(t, err)
	assert.Equal(t, []int{1, 7, 8}, recipientIds(byId))

	count, err := CountSelectedMailRecipients([]int{1, 2, 3, 4, 5, 6, 7, 8}, false)
	require.NoError(t, err)
	assert.Equal(t, 3, count)

	promotionalCount, err := CountSelectedMailRecipients([]int{1, 2, 3, 4, 5, 6, 7, 8}, true)
	require.NoError(t, err)
	assert.Equal(t, 2, promotionalCount)
}

func TestIterateMailRecipientsSendsOnlyToEligibleAccounts(t *testing.T) {
	seedMailRecipientFixture(t)

	var delivered []int
	total, err := IterateMailRecipients(nil, false, 2, func(batch []MailRecipient) error {
		for _, recipient := range batch {
			delivered = append(delivered, recipient.Id)
		}
		return nil
	})
	require.NoError(t, err)
	assert.Equal(t, 3, total)
	assert.Equal(t, []int{1, 7, 8}, delivered)

	var promotional []int
	total, err = IterateMailRecipients(nil, true, 2, func(batch []MailRecipient) error {
		for _, recipient := range batch {
			promotional = append(promotional, recipient.Id)
		}
		return nil
	})
	require.NoError(t, err)
	assert.Equal(t, 2, total)
	assert.Equal(t, []int{1, 8}, promotional)

	var selectedOnly []int
	total, err = IterateMailRecipients([]int{2, 3, 4, 5}, false, 2, func(batch []MailRecipient) error {
		for _, recipient := range batch {
			selectedOnly = append(selectedOnly, recipient.Id)
		}
		return nil
	})
	require.NoError(t, err)
	assert.Equal(t, 0, total)
	assert.Empty(t, selectedOnly)
}

func TestCountMailAudienceReportsInactiveAndDeletedAccountsSeparately(t *testing.T) {
	seedMailRecipientFixture(t)

	audience, err := CountMailAudience()
	require.NoError(t, err)
	assert.Equal(t, int64(7), audience.Total, "deleted accounts are not part of the installation audience")
	assert.Equal(t, int64(3), audience.Addresses)
	assert.Equal(t, int64(2), audience.Marketing)
	assert.Equal(t, int64(1), audience.OptedOut)
	assert.Equal(t, int64(1), audience.NoEmail)
	assert.Equal(t, int64(3), audience.Disabled)
}
