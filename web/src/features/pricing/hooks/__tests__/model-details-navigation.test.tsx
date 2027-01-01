import {
  createMemoryHistory,
  createRootRoute,
  createRoute,
  createRouter,
  RouterProvider,
} from '@tanstack/react-router'
import { render, screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { expect, test, vi } from 'vitest'

import { useModelDetailsNavigation } from '../use-model-details-navigation'

function Catalog() {
  const navigation = useModelDetailsNavigation()
  return (
    <>
      <button
        type='button'
        onClick={() => navigation.handleModelClick('detail-demo')}
      >
        Open model
      </button>
      <button
        type='button'
        onClick={() => navigation.handleDrawerOpenChange(false)}
      >
        Close model
      </button>
      <output>{navigation.selectedModelName ?? 'Catalog'}</output>
    </>
  )
}

test('opening and closing a model keeps catalog filters and prevents a router scroll reset', async () => {
  const root = createRootRoute()
  const catalog = createRoute({
    getParentRoute: () => root,
    path: '/pricing/',
    validateSearch: (search: Record<string, unknown>) => search,
    component: Catalog,
  })
  const router = createRouter({
    routeTree: root.addChildren([catalog]),
    history: createMemoryHistory({
      initialEntries: ['/pricing?group=premium&vendor=acme&view=table'],
    }),
  })
  const navigate = vi.spyOn(router, 'navigate')
  render(<RouterProvider router={router} />)

  await userEvent.click(
    await screen.findByRole('button', { name: 'Open model' })
  )
  await waitFor(() =>
    expect(router.state.location.search).toEqual({
      group: 'premium',
      vendor: 'acme',
      view: 'table',
      model: 'detail-demo',
    })
  )
  expect(screen.getByRole('status')).toHaveTextContent('detail-demo')
  expect(navigate).toHaveBeenLastCalledWith(
    expect.objectContaining({ resetScroll: false })
  )

  await userEvent.click(screen.getByRole('button', { name: 'Close model' }))
  await waitFor(() =>
    expect(router.state.location.search).toEqual({
      group: 'premium',
      vendor: 'acme',
      view: 'table',
    })
  )
  expect(screen.getByRole('status')).toHaveTextContent('Catalog')
  expect(navigate).toHaveBeenLastCalledWith(
    expect.objectContaining({ resetScroll: false })
  )
})
