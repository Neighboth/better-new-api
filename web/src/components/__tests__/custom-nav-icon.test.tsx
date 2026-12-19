import { cleanup, render, screen, waitFor } from '@testing-library/react'
import type { IconBaseProps } from 'react-icons'
import { afterEach, describe, expect, it, vi } from 'vitest'

import { getCustomNavIcon } from '../custom-nav-icon'

vi.mock('react-icons/lu', () => ({
  LuHouse: (props: IconBaseProps) => <svg {...props} />,
}))

afterEach(cleanup)

describe('Custom navigation icons', () => {
  it('shows a fallback immediately while its icon pack loads', async () => {
    const CustomIcon = getCustomNavIcon('LuHouse')

    render(<CustomIcon data-testid='custom-nav-icon' />)

    expect(screen.getByTestId('custom-nav-icon')).toHaveAttribute(
      'data-icon-fallback',
      'true'
    )
    await waitFor(() =>
      expect(screen.getByTestId('custom-nav-icon')).not.toHaveAttribute(
        'data-icon-fallback'
      )
    )
  })

  it('reuses a resolved icon synchronously after the sidebar remounts', async () => {
    const CustomIcon = getCustomNavIcon('LuHouse')
    const first = render(<CustomIcon data-testid='custom-nav-icon' />)
    await waitFor(() =>
      expect(screen.getByTestId('custom-nav-icon')).not.toHaveAttribute(
        'data-icon-fallback'
      )
    )
    first.unmount()
    render(<CustomIcon data-testid='custom-nav-icon' />)
    expect(screen.getByTestId('custom-nav-icon')).not.toHaveAttribute(
      'data-icon-fallback'
    )
  })
})
