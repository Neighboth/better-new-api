import { cleanup, render, screen } from '@testing-library/react'
import { afterEach, expect, it } from 'vitest'

import { StudioDownloadAction } from '../studio-download-action'

afterEach(cleanup)

it('styles history downloads as compact ghost actions while preserving link behavior', () => {
  render(<StudioDownloadAction iconOnly url='/uploads/videos/42/video.mp4' />)
  const link = screen.getByRole('link', { name: 'Download' })
  expect(link).toHaveAttribute('href', '/uploads/videos/42/video.mp4')
  expect(link).toHaveAttribute('download')
  expect(link).toHaveAttribute('aria-disabled', 'false')
  expect(link).toHaveClass('size-7', 'border-transparent', 'hover:bg-muted')
  expect(link).not.toHaveClass('bg-background', 'border-border')
  link.focus()
  expect(link).toHaveFocus()
})

it('keeps an unavailable local download out of the tab order until its URL loads', () => {
  const view = render(<StudioDownloadAction iconOnly />)
  const link = screen.getByRole('link', { name: 'Download' })
  expect(link).not.toHaveAttribute('href')
  expect(link).toHaveAttribute('aria-disabled', 'true')
  expect(link).toHaveAttribute('tabindex', '-1')
  view.rerender(<StudioDownloadAction iconOnly url='blob:local-video' />)
  expect(link).toHaveAttribute('href', 'blob:local-video')
  expect(link).not.toHaveAttribute('tabindex')
  expect(link).toHaveAttribute('aria-disabled', 'false')
})

it('uses the same borderless ghost treatment for the labeled stage download', () => {
  render(<StudioDownloadAction url='/uploads/videos/42/image.png' />)
  const link = screen.getByRole('link', { name: 'Download' })
  expect(link).toHaveTextContent('Download')
  expect(link).toHaveClass('h-7', 'border-transparent', 'hover:bg-muted')
  expect(link).not.toHaveClass('border-border', 'bg-background')
})
