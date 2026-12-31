package common

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"os"
)

// Payment credentials and immutable order verification snapshots use an
// authenticated, row-bound envelope. CRYPTO_SECRET must be stable on all nodes.
func paymentSecretCipher() (cipher.AEAD, error) {
	secret := os.Getenv("CRYPTO_SECRET")
	if secret == "" {
		secret = os.Getenv("SESSION_SECRET")
	}
	if len(secret) < 32 || secret == "random_string" {
		return nil, errors.New("stable payment encryption key is not configured")
	}
	key := sha256.Sum256([]byte(GenerateHMACWithKey([]byte(secret), "payment-credentials:v1")))
	block, err := aes.NewCipher(key[:])
	if err != nil {
		return nil, err
	}
	return cipher.NewGCMWithRandomNonce(block)
}

func SealPaymentSecret(binding string, value []byte) (string, error) {
	box, err := paymentSecretCipher()
	if err != nil {
		return "", err
	}
	return base64.StdEncoding.EncodeToString(box.Seal(nil, nil, value, []byte(binding))), nil
}

func OpenPaymentSecret(binding, value string) ([]byte, error) {
	box, err := paymentSecretCipher()
	if err != nil {
		return nil, err
	}
	sealed, err := base64.StdEncoding.DecodeString(value)
	if err != nil {
		return nil, errors.New("payment credentials unavailable")
	}
	plain, err := box.Open(nil, nil, sealed, []byte(binding))
	if err != nil {
		return nil, errors.New("payment credentials unavailable")
	}
	return plain, nil
}
