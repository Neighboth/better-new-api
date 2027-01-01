package service

import (
	"bytes"
	"crypto"
	"crypto/hmac"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/sha512"
	"crypto/x509"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"encoding/pem"
	"math"
	"sort"
	"strconv"
	"strings"
	"unicode/utf16"

	"github.com/QuantumNous/new-api/common"
)

// Published at https://paygate.to/docs/paygate_callback_public.pem (key id v1).
// Unknown IDs fail closed; rotations require an audited release, never an
// attacker-controlled network key lookup during a webhook.
const payGateV1PEM = `-----BEGIN PUBLIC KEY-----
MIIBIjANBgkqhkiG9w0BAQEFAAOCAQ8AMIIBCgKCAQEAsSTZxO5ze2B2QdkfYUuI
1KgBKcwuKfYq35ktaJFH0m3EfUQhn+6qgTsYHedF/49uFm6UP20tm3/mhwVfcTIa
vdfZhBtcQhyRAa4RDvHlrobZ0y/no99uPqOMLwOCgSRE6LPOpz2hOBM0/p1MX9UV
NiR7XuWDP+JPWEaI0agBK0hEzaEC1foyHv+QgjrM4Mt/1oXl0PDFbP5hVIg6rc7j
q8c4+cyC/iEPWraWnFipBDHA01svSkUoAB8WxlFDwaJ2dh5k1hRlYH2fbZOaGqIh
g1Vxb9qrSEEAZh/PxAtK7NkksvxyPa5eRQpCAyO7LJ2xKOuZ8iFJnI4+iJ76IHRR
TwIDAQAB
-----END PUBLIC KEY-----`

func verifyPayGateSignature(signedURL, signature string, key *rsa.PublicKey) error {
	decoded, err := base64.StdEncoding.DecodeString(signature)
	if err != nil || key == nil {
		return ErrPaymentSignature
	}
	digest := sha256.Sum256([]byte(signedURL))
	if rsa.VerifyPKCS1v15(key, crypto.SHA256, digest[:], decoded) != nil {
		return ErrPaymentSignature
	}
	return nil
}

func payGatePublicKey() (*rsa.PublicKey, error) {
	block, _ := pem.Decode([]byte(payGateV1PEM))
	if block == nil {
		return nil, ErrPaymentSignature
	}
	key, err := x509.ParsePKIXPublicKey(block.Bytes)
	if err != nil {
		return nil, err
	}
	pub, ok := key.(*rsa.PublicKey)
	if !ok {
		return nil, ErrPaymentSignature
	}
	return pub, nil
}

func verifyPaymentHMAC(provider string, body []byte, secret, signature string) error {
	if secret == "" || signature != strings.ToLower(signature) {
		return ErrPaymentSignature
	}
	got, err := hex.DecodeString(signature)
	if err != nil {
		return ErrPaymentSignature
	}
	var expected []byte
	if provider == "nowpayments" {
		canonical, err := canonicalNOWJSON(body, 0)
		if err != nil {
			return err
		}
		mac := hmac.New(sha512.New, []byte(secret))
		_, _ = mac.Write(canonical)
		expected = mac.Sum(nil)
	} else if provider == "epayvista" {
		mac := hmac.New(sha256.New, []byte(secret))
		_, _ = mac.Write(body)
		expected = mac.Sum(nil)
	} else {
		return ErrPaymentSignature
	}
	if !hmac.Equal(got, expected) {
		return ErrPaymentSignature
	}
	return nil
}

// NOWPayments specifies recursive sorting followed by JavaScript JSON.stringify.
// IEEE754 normalization is ONLY for signature interoperability; money always
// takes the separate bounded decimal path. JSON strings are not HTML-escaped.
func canonicalNOWJSON(raw []byte, depth int) ([]byte, error) {
	return canonicalPaymentJSON(raw, depth, true)
}

// CryptoNow preserves arrays while sorting the keys of every nested object.
func canonicalCryptoNowJSON(raw []byte, depth int) ([]byte, error) {
	return canonicalPaymentJSON(raw, depth, false)
}

func canonicalPaymentJSON(raw []byte, depth int, arraysAsObjects bool) ([]byte, error) {
	if depth > 32 {
		return nil, ErrPaymentSignature
	}
	raw = bytes.TrimSpace(raw)
	switch common.GetJsonType(raw) {
	case "object":
		var values map[string]json.RawMessage
		if common.Unmarshal(raw, &values) != nil {
			return nil, ErrPaymentSignature
		}
		keys := make([]string, 0, len(values))
		for k := range values {
			if k == "__proto__" {
				return nil, ErrPaymentSignature
			}
			keys = append(keys, k)
		}
		// Integer-index keys are enumerated numerically by JavaScript objects.
		sort.Slice(keys, func(i, j int) bool {
			a, ae := strconv.ParseUint(keys[i], 10, 32)
			b, be := strconv.ParseUint(keys[j], 10, 32)
			ai := ae == nil && a < 4294967295 && strconv.FormatUint(a, 10) == keys[i]
			bi := be == nil && b < 4294967295 && strconv.FormatUint(b, 10) == keys[j]
			if ai && bi {
				return a < b
			}
			if ai != bi {
				return ai
			}
			a16, b16 := utf16.Encode([]rune(keys[i])), utf16.Encode([]rune(keys[j]))
			for n := 0; n < len(a16) && n < len(b16); n++ {
				if a16[n] != b16[n] {
					return a16[n] < b16[n]
				}
			}
			return len(a16) < len(b16)
		})
		var out bytes.Buffer
		out.WriteByte('{')
		for i, k := range keys {
			if i > 0 {
				out.WriteByte(',')
			}
			key, _ := common.Marshal(k)
			key, _ = canonicalPaymentJSON(key, depth+1, arraysAsObjects)
			out.Write(key)
			out.WriteByte(':')
			value, err := canonicalPaymentJSON(values[k], depth+1, arraysAsObjects)
			if err != nil {
				return nil, err
			}
			out.Write(value)
		}
		out.WriteByte('}')
		return out.Bytes(), nil
	case "array":
		var values []json.RawMessage
		if common.Unmarshal(raw, &values) != nil {
			return nil, ErrPaymentSignature
		}
		var out bytes.Buffer
		// The published JS sortObject reduces every object, including arrays,
		// into {}. JSON.stringify then enumerates numeric array-index keys.
		if arraysAsObjects {
			out.WriteByte('{')
		} else {
			out.WriteByte('[')
		}
		for i, v := range values {
			if i > 0 {
				out.WriteByte(',')
			}
			if arraysAsObjects {
				out.WriteString(`"` + strconv.Itoa(i) + `":`)
			}
			value, err := canonicalPaymentJSON(v, depth+1, arraysAsObjects)
			if err != nil {
				return nil, err
			}
			out.Write(value)
		}
		if arraysAsObjects {
			out.WriteByte('}')
		} else {
			out.WriteByte(']')
		}
		return out.Bytes(), nil
	case "string":
		var text string
		if common.Unmarshal(raw, &text) != nil {
			return nil, ErrPaymentSignature
		}
		value, err := common.Marshal(text)
		value = bytes.ReplaceAll(value, []byte(`\u003c`), []byte("<"))
		value = bytes.ReplaceAll(value, []byte(`\u003e`), []byte(">"))
		value = bytes.ReplaceAll(value, []byte(`\u0026`), []byte("&"))
		value = bytes.ReplaceAll(value, []byte(`\u2028`), []byte("\u2028"))
		value = bytes.ReplaceAll(value, []byte(`\u2029`), []byte("\u2029"))
		return value, err
	case "boolean", "null":
		var value interface{}
		if common.Unmarshal(raw, &value) != nil {
			return nil, ErrPaymentSignature
		}
		return raw, nil
	case "number":
		var number json.Number
		if common.Unmarshal(raw, &number) != nil {
			return nil, ErrPaymentSignature
		}
		n, err := strconv.ParseFloat(number.String(), 64)
		if err != nil || math.IsNaN(n) || math.IsInf(n, 0) {
			return nil, ErrPaymentSignature
		}
		if n == 0 {
			return []byte("0"), nil
		}
		format := byte('f')
		if math.Abs(n) < 1e-6 || math.Abs(n) >= 1e21 {
			format = 'e'
		}
		text := strconv.FormatFloat(n, format, -1, 64)
		text = strings.ReplaceAll(text, "e-0", "e-")
		text = strings.ReplaceAll(text, "e+0", "e+")
		return []byte(text), nil
	}
	return nil, ErrPaymentSignature
}
