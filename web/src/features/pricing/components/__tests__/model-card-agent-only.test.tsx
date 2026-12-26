import { cleanup, render, screen } from '@testing-library/react'
import type { ReactNode } from 'react'
import { afterEach, describe, expect, test, vi } from 'vitest'

import type { PricingModel } from '../../types'
import { ModelCard } from '../model-card'

vi.mock('@/components/ui/markdown', () => ({
  Markdown: (props: { children: ReactNode }) => <div>{props.children}</div>,
}))
vi.mock('@/lib/lobe-icon', () => ({ getLobeIcon: () => null }))

const baseModel: PricingModel = {
  id: 1,
  model_name: 'gpt-5-codex',
  quota_type: 0,
  model_ratio: 1,
  completion_ratio: 1,
  enable_groups: ['default'],
  supported_endpoint_types: [],
}

afterEach(() => {
  cleanup()
})

describe('ModelCard agent-only badge', () => {
  test('shows the Agent Only badge for agent-only models', () => {
    render(
      <ModelCard model={{ ...baseModel, agent_only: true }} onClick={vi.fn()} />
    )
    expect(screen.getByText('Agent Only')).toBeVisible()
  })

  test('hides the Agent Only badge for models with regular channels', () => {
    render(<ModelCard model={baseModel} onClick={vi.fn()} />)
    expect(screen.queryByText('Agent Only')).not.toBeInTheDocument()
  })

  test('shows the Anonymous badge for models allowed without an API key', () => {
    render(
      <ModelCard model={{ ...baseModel, anonymous: true }} onClick={vi.fn()} />
    )
    expect(screen.getByText('Anonymous')).toBeVisible()
  })

  test('hides the Anonymous badge for key-only models', () => {
    render(<ModelCard model={baseModel} onClick={vi.fn()} />)
    expect(screen.queryByText('Anonymous')).not.toBeInTheDocument()
  })
})
