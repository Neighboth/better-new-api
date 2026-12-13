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
import { ERROR_MESSAGES } from '../../constants'

type RequestErrorLike = {
  message?: string
  response?: {
    status?: number
    data?: {
      error?: {
        code?: string
        message?: string
      }
      discord_gate?: { gated_models?: string[] }
      message?: string
    }
  }
}

export type RequestErrorDetails = {
  errorCode?: string
  errorMessage: string
  status?: number
  restrictedModel?: string
}

export function stopsModelRetry(status?: number, code?: string): boolean {
  return (
    status === 403 ||
    status === 429 ||
    status === 503 ||
    code === 'STUDIO_DISCORD_GATE_REQUIRED' ||
    code === 'DISCORD_GATE_UNAVAILABLE' ||
    code === 'model_window_exceeded'
  )
}

export function parseRequestErrorDetails(error: unknown): RequestErrorDetails {
  const requestError = error as RequestErrorLike
  const data = requestError?.response?.data
  const target = data?.discord_gate?.gated_models?.[0]

  return {
    status: requestError?.response?.status,
    restrictedModel: typeof target === 'string' ? target : undefined,
    errorCode: data?.error?.code || undefined,
    errorMessage:
      data?.error?.message ||
      data?.message ||
      requestError?.message ||
      ERROR_MESSAGES.API_REQUEST_ERROR,
  }
}
