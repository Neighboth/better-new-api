import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { render, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { useState } from 'react'
import { afterEach, expect, it, vi } from 'vitest'

import { api } from '@/lib/api'

import { usePlaygroundOptions } from '../use-playground-options'

afterEach(() => {
  vi.restoreAllMocks()
})

function ModelPicker(props: { initialModel: string }) {
  const [selected, setSelected] = useState('')
  usePlaygroundOptions({
    initialModel: props.initialModel,
    currentGroup: 'default',
    currentModel: selected,
    setGroups: () => {},
    setModels: () => {},
    updateConfig(key, value) {
      if (key === 'model') setSelected(String(value))
    },
  })
  return (
    <>
      <output>{selected}</output>
      <button type='button' onClick={() => setSelected('other')}>
        Switch
      </button>
    </>
  )
}

it('honors a catalog request when defaults arrive late, keeps manual changes and skips hidden models', async () => {
  const user = userEvent.setup()
  const client = new QueryClient({
    defaultOptions: { queries: { staleTime: Infinity, retry: false } },
  })
  client.setQueryData(
    ['playground-models', 'default'],
    ['default-model', 'requested', 'hidden', 'other'].map((value) => ({
      value,
      label: value,
    }))
  )
  client.setQueryData(
    ['playground-groups'],
    [{ label: 'default', value: 'default' }]
  )
  let publishRuntime!: () => void
  const runtime = new Promise<void>((resolve) => {
    publishRuntime = resolve
  })
  vi.spyOn(api, 'get').mockImplementation(async () => {
    await runtime
    return {
      data: {
        success: true,
        data: {
          playground: {
            default_model: 'default-model',
            hidden_models: ['hidden'],
          },
        },
      },
    }
  })
  const picker = (name: string) => (
    <QueryClientProvider client={client}>
      <ModelPicker initialModel={name} />
    </QueryClientProvider>
  )
  const { rerender } = render(picker('requested'))
  publishRuntime()
  expect(await screen.findByText('requested')).toBeVisible()
  await user.click(screen.getByRole('button', { name: 'Switch' }))
  expect(screen.getByRole('status')).toHaveTextContent('other')
  rerender(picker('hidden'))
  expect(screen.getByRole('status')).toHaveTextContent('other')
  rerender(picker('default-model'))
  expect(screen.getByRole('status')).toHaveTextContent('default-model')
})
