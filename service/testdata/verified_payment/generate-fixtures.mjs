// Run with `bun service/testdata/verified_payment/generate-fixtures.mjs`.
// Local, synthetic fixtures: no provider connection, account or payment.
import { createHmac, generateKeyPairSync, sign } from 'node:crypto'
import { writeFileSync } from 'node:fs'

// Verbatim algorithm from the official NOWPayments Postman documentation:
// https://documenter.getpostman.com/view/7907941/2s93JusNJt
function sortObject(obj) {
  return Object.keys(obj)
    .sort()
    .reduce((result, key) => {
      result[key] =
        obj[key] && typeof obj[key] === 'object'
          ? sortObject(obj[key])
          : obj[key]
      return result
    }, {})
}

const secret = 'local-fixture-secret-not-a-merchant-credential'
const nowBodies = [
  '{"payment_id":123456789,"payment_status":"finished","price_amount":10.00,"pay_amount":15,"actually_paid":15,"pay_currency":"trx","price_currency":"usd","order_id":"local-order","fee":{"withdrawalFee":0,"depositFee":0.09853637216235617,"currency":"btc"}}',
  '{"z":[{"z":3,"a":true},null,[2,1]],"empty":[],"decimal":1.2300,"tiny":1e-7,"edge":1e-6,"huge":1e21,"negzero":-0,"text":"<>&/é😀\\n\\u2028","\uE000":1,"😀":2,"2":2,"10":10}',
]
const now = nowBodies.map((body) => {
  const canonical = JSON.stringify(sortObject(JSON.parse(body)))
  return {
    body,
    canonical,
    signature: createHmac('sha512', secret).update(canonical).digest('hex'),
  }
})
const epayBody =
  '{"reference_id":"11111111-2222-4333-8444-555555555555","status":"CLOSED","amount_in_usd":"10.00","amount_requested_usd":"10.00","amount_received_usd":"9.90","card_fee_absorbed_usd":"0.10","network":"base","blockchain_code":"base","token":"USDC"}'
const keys = generateKeyPairSync('rsa', { modulusLength: 2048 })
const signedURL =
  'https://merchant.example/api/payments/webhook/paygate/production?order_id=local-order&value_coin=10.00&coin=polygon_usdc&x=one%20two'
const fixture = {
  source:
    'Synthetic local fixtures; official algorithms, not provider-signed production callbacks.',
  secret,
  now,
  epayvista: {
    body: epayBody,
    signature: createHmac('sha256', secret).update(epayBody).digest('hex'),
  },
  paygate: {
    signed_url: signedURL,
    public_key: keys.publicKey.export({ type: 'spki', format: 'pem' }),
    signature: sign(
      'RSA-SHA256',
      Buffer.from(signedURL),
      keys.privateKey
    ).toString('base64'),
  },
}
writeFileSync(
  new URL('./signatures.json', import.meta.url),
  `${JSON.stringify(fixture, null, 2)}\n`
)
console.log(
  'Wrote synthetic HMAC-SHA512, raw-body HMAC-SHA256 and RSA-SHA256 fixtures; no network used.'
)
