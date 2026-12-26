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
import { act, renderHook } from '@testing-library/react'
import { beforeEach, describe, expect, test, vi } from 'vitest'

const mocks = vi.hoisted(() => ({
  toastSuccess: vi.fn(),
  toastError: vi.fn(),
  requestPayment: vi.fn(),
  submitPaymentForm: vi.fn(),
  open: vi.fn(),
}))

vi.mock('sonner', () => ({
  toast: { success: mocks.toastSuccess, error: mocks.toastError },
}))

vi.mock('../api', async (importOriginal) => {
  const actual = await importOriginal<typeof import('../api')>()
  return {
    ...actual,
    requestPayment: mocks.requestPayment,
    requestStripePayment: vi.fn(),
    calculateAmount: vi.fn(),
    calculateStripeAmount: vi.fn(),
    calculateWaffoAmount: vi.fn(),
    calculateWaffoPancakeAmount: vi.fn(),
    isApiSuccess: actual.isApiSuccess,
  }
})

vi.mock('../lib', async (importOriginal) => {
  const actual = await importOriginal<typeof import('../lib')>()
  return {
    ...actual,
    submitPaymentForm: mocks.submitPaymentForm,
  }
})

import { usePayment } from './use-payment'

describe('ePay payment processing', () => {
  beforeEach(() => {
    vi.clearAllMocks()
    mocks.toastError.mockReset()
    mocks.toastSuccess.mockReset()
    mocks.requestPayment.mockReset()
    mocks.submitPaymentForm.mockReset()
    mocks.open = vi.fn()
    vi.stubGlobal('open', mocks.open)
  })

  test('submits the ePay form for a successful gateway payload', async () => {
    mocks.requestPayment.mockResolvedValue({
      message: 'success',
      data: { pid: '1001', sign: 'sig', type: 'alipay' },
      url: 'https://pay.example.com/submit.php',
    })

    const { result } = renderHook(() => usePayment())
    let ok = false
    await act(async () => {
      ok = await result.current.processPayment(10, 'alipay')
    })

    expect(ok).toBe(true)
    expect(mocks.submitPaymentForm).toHaveBeenCalledWith(
      'https://pay.example.com/submit.php',
      { pid: '1001', sign: 'sig', type: 'alipay' }
    )
    expect(mocks.toastError).not.toHaveBeenCalled()
  })

  test('localizes a top-up quota limit rejection from its error code', async () => {
    mocks.requestPayment.mockResolvedValue({
      success: false,
      message: 'error',
      data: 'top-up quota limit exceeded',
      code: 'TOPUP_QUOTA_LIMIT_EXCEEDED',
    })

    const { result } = renderHook(() => usePayment())
    let ok = true
    await act(async () => {
      ok = await result.current.processPayment(10, 'alipay')
    })

    expect(ok).toBe(false)
    expect(mocks.toastError).toHaveBeenCalledWith(
      'Top-up failed because your wallet balance has reached the maximum allowed limit. Contact the administrator.'
    )
  })

  test('shows the backend error detail instead of the generic error marker', async () => {
    mocks.requestPayment.mockResolvedValue({
      message: 'error',
      data: '支付方式不存在',
    })

    const { result } = renderHook(() => usePayment())
    let ok = true
    await act(async () => {
      ok = await result.current.processPayment(10, 'alipay')
    })

    expect(ok).toBe(false)
    expect(mocks.toastError).toHaveBeenCalledWith('支付方式不存在')
    expect(mocks.toastError).not.toHaveBeenCalledWith('error')
  })

  test('opens a plain payment URL when the gateway returns no form fields', async () => {
    mocks.requestPayment.mockResolvedValue({
      message: 'success',
      data: {},
      url: 'https://pay.example.com/checkout',
    })

    const { result } = renderHook(() => usePayment())
    let ok = false
    await act(async () => {
      ok = await result.current.processPayment(10, 'alipay')
    })

    expect(ok).toBe(true)
    expect(mocks.open).toHaveBeenCalledWith(
      'https://pay.example.com/checkout',
      '_blank'
    )
    expect(mocks.submitPaymentForm).not.toHaveBeenCalled()
  })
})
