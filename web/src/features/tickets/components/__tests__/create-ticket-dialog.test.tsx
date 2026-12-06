import { fireEvent, render, screen } from '@testing-library/react'
import type { ReactNode } from 'react'
import { I18nextProvider, initReactI18next } from 'react-i18next'
import { afterEach, describe, expect, it, vi } from 'vitest'

import { CreateTicketDialog } from '../create-ticket-dialog'

const i18n = (await import('i18next')).default
await i18n.use(initReactI18next).init({ lng: 'en', resources: {} })

vi.mock('@/components/dialog', () => ({
  Dialog: (props: { children: ReactNode; footer?: ReactNode }) => (
    <div>
      {props.children}
      {props.footer}
    </div>
  ),
}))

vi.mock('@/features/auth/hooks/use-captcha', () => ({
  useCaptcha: () => ({
    isCaptchaEnabled: true,
    providers: [{ type: 'turnstile', siteKey: 'site-key' }],
  }),
}))

vi.mock('@/features/auth/components/captcha-dialog', () => ({
  InlineCaptchaChallenge: (props: {
    onChange: (token: string, provider: string) => void
  }) => (
    <button
      type='button'
      onClick={() => props.onChange('one-time-token', 'turnstile')}
    >
      Solve challenge
    </button>
  ),
}))

vi.mock('../../api', () => ({ createTicket: vi.fn() }))

afterEach(() => vi.clearAllMocks())

describe('CreateTicketDialog captcha requirement', () => {
  it('keeps submission disabled until a configured challenge is solved', () => {
    render(
      <I18nextProvider i18n={i18n}>
        <CreateTicketDialog open onOpenChange={vi.fn()} onSuccess={vi.fn()} />
      </I18nextProvider>
    )

    fireEvent.change(screen.getByLabelText('Subject / Title'), {
      target: { value: 'Support request' },
    })
    fireEvent.change(screen.getByLabelText('Detailed Message'), {
      target: { value: 'Please help' },
    })

    const submitButton = screen.getByRole('button', { name: 'Submit Ticket' })
    expect(submitButton).toBeDisabled()

    fireEvent.click(screen.getByRole('button', { name: 'Solve challenge' }))
    expect(submitButton).toBeEnabled()
  })
})
