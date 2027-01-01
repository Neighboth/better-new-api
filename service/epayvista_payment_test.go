package service

import (
	"testing"

	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/setting"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// The documented sequence is UNDERPAID, UNDERPAID_RELEASED, then CLOSED. Releasing
// a short payment is a settlement notification, not completion of the order.
func TestEPayVistaReleasedShortPaymentWaitsForClosedAndNeverReversesCredit(t *testing.T) {
	db := setupVerifiedServiceDB(t)
	order, config := seedVerifiedServiceOrder(t, setting.GatewayEPayVista)
	payload := map[string]string{
		"reference_id": order.ProviderReference, "amount_requested_usd": "10.00",
		"amount_in_usd": "6.00", "amount_received_usd": "6.00",
		"status": "UNDERPAID", "network": "base", "token": "USDC", "blockchain_code": "BASE",
	}
	for _, status := range []string{"UNDERPAID", "UNDERPAID_RELEASED", "UNDERPAID_RELEASED"} {
		payload["status"] = status
		require.NoError(t, deliverVerifiedWebhook(t, order.Provider, order.Environment, config.Profile().CallbackSecret, payload))
		row, err := model.FindPaymentOrder(order.ID, 1)
		require.NoError(t, err)
		assert.Equal(t, status, row.ProviderStatus)
		assert.Equal(t, "0", row.AccountedUSD)
		var user model.User
		require.NoError(t, db.First(&user, 1).Error)
		assert.Equal(t, 100, user.Quota, "a released short payment does not complete the order")
	}
	payload["status"], payload["amount_in_usd"], payload["amount_received_usd"] = "CLOSED", "10.00", "10.00"
	require.NoError(t, deliverVerifiedWebhook(t, order.Provider, order.Environment, config.Profile().CallbackSecret, payload))
	require.NoError(t, deliverVerifiedWebhook(t, order.Provider, order.Environment, config.Profile().CallbackSecret, payload))
	payload["status"], payload["amount_in_usd"], payload["amount_received_usd"] = "UNDERPAID_RELEASED", "6.00", "6.00"
	require.NoError(t, deliverVerifiedWebhook(t, order.Provider, order.Environment, config.Profile().CallbackSecret, payload))
	row, err := model.FindPaymentOrder(order.ID, 1)
	require.NoError(t, err)
	assert.Equal(t, "paid", row.Status)
	assert.Equal(t, "10.00", row.AccountedUSD)
	var user model.User
	require.NoError(t, db.First(&user, 1).Error)
	assert.Equal(t, 1100, user.Quota, "duplicate and late events neither credit twice nor reverse credit")
}
