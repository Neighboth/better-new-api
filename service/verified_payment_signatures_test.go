package service

import (
	"crypto/rsa"
	"crypto/x509"
	"encoding/pem"
	"os"
	"strings"
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/setting"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type verifiedSignatureFixtures struct {
	Secret  string                                        `json:"secret"`
	NOW     []struct{ Body, Canonical, Signature string } `json:"now"`
	EPV     struct{ Body, Signature string }              `json:"epayvista"`
	PayGate struct {
		URL       string `json:"signed_url"`
		PublicKey string `json:"public_key"`
		Signature string
	} `json:"paygate"`
}

func readVerifiedSignatureFixtures(t *testing.T) verifiedSignatureFixtures {
	t.Helper()
	body, err := os.ReadFile("testdata/verified_payment/signatures.json")
	require.NoError(t, err)
	var fixtures verifiedSignatureFixtures
	require.NoError(t, common.Unmarshal(body, &fixtures))
	return fixtures
}

func TestVerifiedPaymentNOWOfficialJavaScriptFixtures(t *testing.T) {
	fixtures := readVerifiedSignatureFixtures(t)
	for _, fixture := range fixtures.NOW {
		canonical, err := canonicalNOWJSON([]byte(fixture.Body), 0)
		require.NoError(t, err)
		assert.Equal(t, fixture.Canonical, string(canonical))
		assert.NoError(t, verifyPaymentHMAC(setting.GatewayNOWPayments, []byte(fixture.Body), fixtures.Secret, fixture.Signature))
		assert.Error(t, verifyPaymentHMAC(setting.GatewayNOWPayments, []byte(fixture.Body), "wrong-secret", fixture.Signature))
		assert.Error(t, verifyPaymentHMAC(setting.GatewayNOWPayments, []byte(fixture.Body), fixtures.Secret, strings.Repeat("0", 128)))
	}
}

func TestVerifiedPaymentEPVAuthenticatesExactBodyBytes(t *testing.T) {
	fixtures := readVerifiedSignatureFixtures(t)
	assert.NoError(t, verifyPaymentHMAC(setting.GatewayEPayVista, []byte(fixtures.EPV.Body), fixtures.Secret, fixtures.EPV.Signature))
	assert.Error(t, verifyPaymentHMAC(setting.GatewayEPayVista, []byte(fixtures.EPV.Body+"\n"), fixtures.Secret, fixtures.EPV.Signature))
	assert.Error(t, verifyPaymentHMAC(setting.GatewayEPayVista, []byte(fixtures.EPV.Body), "wrong-secret", fixtures.EPV.Signature))
	assert.Error(t, verifyPaymentHMAC(setting.GatewayEPayVista, []byte(fixtures.EPV.Body), fixtures.Secret, strings.ToUpper(fixtures.EPV.Signature)))
}

func TestVerifiedPaymentPayGateAuthenticatesUntouchedCallbackURL(t *testing.T) {
	fixture := readVerifiedSignatureFixtures(t).PayGate
	block, _ := pem.Decode([]byte(fixture.PublicKey))
	require.NotNil(t, block)
	key, err := x509.ParsePKIXPublicKey(block.Bytes)
	require.NoError(t, err)
	publicKey, ok := key.(*rsa.PublicKey)
	require.True(t, ok)
	assert.NoError(t, verifyPayGateSignature(fixture.URL, fixture.Signature, publicKey))
	assert.Error(t, verifyPayGateSignature(strings.Replace(fixture.URL, "%20", "+", 1), fixture.Signature, publicKey))
	assert.Error(t, verifyPayGateSignature(strings.Replace(fixture.URL, "merchant.example", "attacker.example", 1), fixture.Signature, publicKey))
	officialKey, err := payGatePublicKey()
	require.NoError(t, err)
	assert.Error(t, verifyPayGateSignature(fixture.URL, fixture.Signature, officialKey), "a local signature must not authenticate as PayGate")
}
