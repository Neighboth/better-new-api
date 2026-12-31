import { cleanup, render, screen, within } from '@testing-library/react'
import { afterEach, expect, test } from 'vitest'

import { VideoResolutionPrices } from '../video-resolution-prices'

afterEach(cleanup)

test('video tariffs show separate resolution rows with the selected group multiplier', () => {
  render(
    <VideoResolutionPrices
      prices={{ '2160p': 0.2, '1080p': 0.08 }}
      groupRatio={0.5}
    />
  )
  const list = screen.getByRole('region', {
    name: 'Video prices by resolution (USD/s)',
  })
  expect(within(list).getByText('1080p')).toBeVisible()
  expect(within(list).getByText('4K / 2160p')).toBeVisible()
  expect(within(list).getByText('$0.04 / second')).toBeVisible()
  expect(within(list).getByText('$0.1 / second')).toBeVisible()
})
