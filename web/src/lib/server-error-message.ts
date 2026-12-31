/*
Copyright (C) 2023-2026 QuantumNous

This program is free software: you can redistribute it and/or modify
it under the terms of the GNU Affero General Public License as
published by the Free Software Foundation, either version 3 of the
License, or (at your option) any later version.

This program is distributed in the hope that it will be useful,
but WITHOUT ANY WARRANTY; without even the implied warranty of
MERCHANTABILITY or FITNESS FOR A PARTICULAR PURPOSE. See the
GNU Affero General Public License for more details.

You should have received a copy of the GNU Affero General Public License
along with this program. If not, see <https://www.gnu.org/licenses/>.

For commercial licensing, please contact support@quantumnous.com
*/
const serverErrorMessageKeys = {
  AUTH_SESSION_LIMIT:
    'Too many active login sessions. On a device where you are already signed in, open Login sessions and use “Sign out other sessions” to revoke them. If you cannot access a signed-in device, reset your password to sign out all sessions.',
  AUTH_SESSION_ISSUANCE_LIMIT:
    'Too many login sessions were created recently. Please wait for the rolling window to pass, then try again.',
  PUBLIC_AUTH_UNAVAILABLE:
    'Service temporarily unavailable. Please try again later.',
  TELEGRAM_BIND_DISABLED: 'Telegram binding is disabled.',
  TELEGRAM_BIND_INVALID_REQUEST:
    'The Telegram authorization request is invalid or expired.',
  TELEGRAM_BIND_FLOW_INVALID:
    'This Telegram binding request has expired or has already been used.',
  TELEGRAM_BIND_SESSION_INVALID:
    'The login session that started this Telegram binding is no longer valid.',
  TELEGRAM_BIND_ALREADY_BOUND: 'This Telegram account is already bound.',
  TELEGRAM_BIND_USER_DELETED: 'This user account no longer exists.',
  TELEGRAM_BIND_USER_DISABLED: 'This user account is disabled.',
  TELEGRAM_BIND_INTERNAL_ERROR: 'Telegram binding failed. Please try again.',
  FT_DISABLED: 'Fine-tuning is disabled in System Settings',
  FT_INSUFFICIENT_BALANCE:
    'Insufficient balance for estimated fine-tuning cost',
  FT_JOB_NOT_FOUND: 'Fine-tuning job not found',
  FT_MODEL_NOT_READY:
    'Model is not ready for download yet; training must complete first',
  FT_MODEL_EXPIRED: 'Model files have expired and been purged from storage',
  FT_MODEL_MISSING: 'Model archive file not found on disk',
  FT_GGUF_UNSUPPORTED:
    'GGUF files are inference-only and cannot be fine-tuned. Please select a .safetensors, .pt, or .bin file.',
  FT_SERVING_DISABLED:
    'Fine-tuned model hosting is disabled in System Settings',
  FT_SERVING_INSUFFICIENT_BALANCE:
    'Insufficient balance to activate this model',
  FT_SERVING_NO_PROVIDER:
    'No enabled compute provider account supports the selected accelerator',
  FT_SERVING_GPU_DISABLED:
    'Selected accelerator is not enabled for model hosting',
  FT_SERVING_ALREADY_ACTIVE:
    'This fine-tuned model is already starting or running',
  FT_STORAGE_QUOTA_EXCEEDED:
    'Global fine-tuning storage limit reached. Delete old models or ask an administrator to raise the limit.',
  FT_INVALID_MODEL_ID:
    'Invalid Model ID format. Use letters, numbers, hyphens (-), underscores (_), dots (.), or colons (:).',
  FT_MODEL_ID_EXISTS: 'You already have a fine-tuned model with this Model ID',
  STUDIO_DISCORD_GATE_REQUIRED:
    'You must link your Discord account and join our Discord server to use this model.',
  EMAIL_DOMAIN_WHITELIST_LIVE_SUPPORT:
    'The administrator has enabled the email domain whitelist, and this email address is not allowed. Use a whitelisted email address or a phone number.',
  EMAIL_DOMAIN_WHITELIST:
    "The administrator has enabled the email domain name whitelist, and your email address is not allowed due to special symbols or it's not in the whitelist.",
  EMAIL_ALIAS_RESTRICTED:
    'The administrator has enabled email alias restriction, and your email address was rejected because it contains special symbols.',
  LIVE_SUPPORT_DISABLED: 'Live support is disabled.',
  LIVE_SUPPORT_CONCURRENT_LIMIT:
    'An active live support session already exists from your IP address. Please continue your existing conversation or wait until it is closed.',
  LIVE_SUPPORT_DAILY_GUEST_LIMIT:
    'Daily guest live support limit reached for your IP address. Please sign in or try again tomorrow.',
  LIVE_SUPPORT_MEDIA_TYPE_NOT_ALLOWED:
    'Only image and video files are allowed in live support',
  LIVE_SUPPORT_CONTACT_REQUIRED:
    'Please enter your contact information and message',
  INVALID_CONTACT_FORMAT: 'Please enter a valid email address or phone number',
  TICKET_ATTACHMENT_ACTIVE_CONTENT:
    'Active web or script content is not permitted in support attachments',
  EMAIL_VERIFICATION_DAILY_LIMIT:
    'Daily email verification limit reached for this IP address (max 20 per day). Please try again tomorrow.',
  EMAIL_VERIFICATION_RATE_LIMIT:
    'Too many verification requests, please wait before trying again.',
  AUTH_USER_RESTRICTED:
    'Live support is not available for restricted accounts.',
  RATE_LIMIT_EXCEEDED: 'Too many requests, please try again later.',
  MODEL_RATE_LIMIT_EXCEEDED:
    'Rate limit exceeded: at most {{limit}} requests per {{minutes}} minutes.',
  MODEL_TOTAL_RATE_LIMIT_EXCEEDED:
    'Total request rate limit exceeded: at most {{limit}} requests (including failed requests) per {{minutes}} minutes.',
  rate_limit_check_failed:
    'Failed to verify request rate limit. Please try again later.',
  TOPUP_QUOTA_LIMIT_EXCEEDED:
    'Top-up failed because your wallet balance has reached the maximum allowed limit. Contact the administrator.',
  TOPUP_AMOUNT_TOO_LARGE: 'The maximum single top-up amount is {{max}}.',
  REDEEM_FAILED: 'Redemption failed, please try again later',
  REDEEM_LIMIT_REACHED: 'Redemption code usage limit reached',
  REDEEM_ALREADY_USED: 'You have already used this redemption code',
  REDEMPTION_INVALID_LIMIT:
    'Distinct-account limit must be an integer between 0 and 2147483647',
  REDEEM_INVALID_AMOUNT: 'This redemption code has an invalid amount',
  REDEEM_BALANCE_LIMIT:
    'Your balance cannot accept this redemption code. Contact the administrator.',
} as const

function isRecord(value: unknown): value is Record<string, unknown> {
  return Boolean(value) && typeof value === 'object'
}

function serverErrorPayload(value: unknown): Record<string, unknown> | null {
  if (!isRecord(value)) return null

  const response = value.response
  if (isRecord(response) && isRecord(response.data)) {
    return response.data
  }
  return value
}

export function getServerErrorMessageKey(value: unknown): string | null {
  const payload = serverErrorPayload(value)
  if (!payload) return null

  let directCode: string | null = null
  if (typeof payload.code === 'string') {
    directCode = payload.code
  } else if (
    isRecord(payload.error) &&
    typeof payload.error.code === 'string'
  ) {
    directCode = payload.error.code
  }
  if (directCode) {
    const found =
      serverErrorMessageKeys[directCode as keyof typeof serverErrorMessageKeys]
    if (found) return found
  }

  return null
}

export function getLocalizedServerErrorMessage(
  value: unknown,
  translate: (key: string, opts?: Record<string, unknown>) => string
): string | null {
  const payload = serverErrorPayload(value)
  const status =
    isRecord(value) &&
    isRecord(value.response) &&
    typeof value.response.status === 'number'
      ? value.response.status
      : undefined

  if (payload) {
    const errObj = isRecord(payload.error) ? payload.error : null
    let code = ''
    if (typeof payload.code === 'string') {
      code = payload.code
    } else if (errObj && typeof errObj.code === 'string') {
      code = errObj.code
    }

    if (code === 'PUBLIC_AUTH_LIMIT' && status !== 429) {
      return translate(serverErrorMessageKeys.RATE_LIMIT_EXCEEDED)
    }

    if (
      code === 'MODEL_RATE_LIMIT_EXCEEDED' ||
      code === 'MODEL_TOTAL_RATE_LIMIT_EXCEEDED'
    ) {
      const limit = Number(errObj?.limit ?? payload.limit ?? 0)
      const minutes = Number(
        errObj?.window_minutes ?? payload.window_minutes ?? 0
      )
      if (limit > 0 && minutes > 0) {
        return translate(serverErrorMessageKeys[code], { limit, minutes })
      }
      return translate(serverErrorMessageKeys.RATE_LIMIT_EXCEEDED)
    }

    if (code === 'TOPUP_AMOUNT_TOO_LARGE') {
      const max = Number(payload.max ?? errObj?.max ?? 0)
      if (Number.isFinite(max) && max > 0) {
        return translate(serverErrorMessageKeys.TOPUP_AMOUNT_TOO_LARGE, {
          max: max.toLocaleString(),
        })
      }
    }

    const key = getServerErrorMessageKey(value)
    if (key) {
      return translate(key)
    }

    let rawMsg = ''
    if (typeof payload.message === 'string') {
      rawMsg = payload.message
    } else if (errObj && typeof errObj.message === 'string') {
      rawMsg = errObj.message
    }
    if (rawMsg) {
      const zhTotal = rawMsg.match(
        /(\d+)\s*分钟内最多请求\s*(\d+)\s*次.*包括失败/
      )
      if (zhTotal) {
        return translate(
          serverErrorMessageKeys.MODEL_TOTAL_RATE_LIMIT_EXCEEDED,
          {
            minutes: Number(zhTotal[1]),
            limit: Number(zhTotal[2]),
          }
        )
      }
      const zhSucc = rawMsg.match(/(\d+)\s*分钟内最多请求\s*(\d+)\s*次/)
      if (zhSucc) {
        return translate(serverErrorMessageKeys.MODEL_RATE_LIMIT_EXCEEDED, {
          minutes: Number(zhSucc[1]),
          limit: Number(zhSucc[2]),
        })
      }
      const enTotal = rawMsg.match(
        /Total request rate limit exceeded: at most (\d+) requests .* per (\d+) minutes/i
      )
      if (enTotal) {
        return translate(
          serverErrorMessageKeys.MODEL_TOTAL_RATE_LIMIT_EXCEEDED,
          {
            limit: Number(enTotal[1]),
            minutes: Number(enTotal[2]),
          }
        )
      }
      const enSucc = rawMsg.match(
        /Rate limit exceeded: at most (\d+) requests per (\d+) minutes/i
      )
      if (enSucc) {
        return translate(serverErrorMessageKeys.MODEL_RATE_LIMIT_EXCEEDED, {
          limit: Number(enSucc[1]),
          minutes: Number(enSucc[2]),
        })
      }
      if (/too many requests|rate limit/i.test(rawMsg)) {
        return translate(serverErrorMessageKeys.RATE_LIMIT_EXCEEDED)
      }
    }
  }

  if (status === 429) {
    const retryHeader =
      isRecord(value) &&
      isRecord(value.response) &&
      isRecord(value.response.headers)
        ? (value.response.headers['retry-after'] ??
          value.response.headers['Retry-After'])
        : undefined
    const retryAfter = Number.parseInt(String(retryHeader ?? ''), 10)
    if (Number.isFinite(retryAfter) && retryAfter > 0) {
      const totalSecs = Math.max(1, Math.floor(retryAfter))
      const hours = Math.floor(totalSecs / 3600)
      const minutes = Math.floor((totalSecs % 3600) / 60)
      const secs = totalSecs % 60
      const parts: string[] = []
      if (hours > 0) parts.push(`${hours} ${translate('hours')}`)
      if (minutes > 0) parts.push(`${minutes} ${translate('minutes')}`)
      if (secs > 0 || parts.length === 0) {
        parts.push(`${secs} ${translate('seconds')}`)
      }
      return translate(
        'Rate limit exceeded. Please try again in {{duration}}.',
        { duration: parts.join(' ') }
      )
    }
    return translate(serverErrorMessageKeys.RATE_LIMIT_EXCEEDED)
  }
  if (status === 503) {
    return translate('Service temporarily unavailable. Please try again later.')
  }
  if (status === 413) {
    return translate('The file is too large. Please choose a smaller file.')
  }
  if (status === 403) {
    return translate('Access denied. Please refresh the page and try again.')
  }
  if (status === 401) {
    return translate('Session expired!')
  }
  if (typeof status === 'number' && status >= 500) {
    return translate('Server error occurred. Please try again later.')
  }

  const errMessage =
    isRecord(value) && typeof value.message === 'string' ? value.message : ''
  if (/Request failed with status code 429/i.test(errMessage)) {
    return translate(serverErrorMessageKeys.RATE_LIMIT_EXCEEDED)
  }
  if (/Request failed with status code 503/i.test(errMessage)) {
    return translate('Service temporarily unavailable. Please try again later.')
  }
  if (/Request failed with status code 413/i.test(errMessage)) {
    return translate('The file is too large. Please choose a smaller file.')
  }
  if (/Request failed with status code 403/i.test(errMessage)) {
    return translate('Access denied. Please refresh the page and try again.')
  }
  if (/Request failed with status code 5\d\d/i.test(errMessage)) {
    return translate('Server error occurred. Please try again later.')
  }
  if (/Network Error|timeout of \d+ms exceeded/i.test(errMessage)) {
    return translate(
      'Network error. Please check your connection and try again.'
    )
  }

  return null
}
