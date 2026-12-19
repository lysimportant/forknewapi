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
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { render, screen } from '@testing-library/react'
import { describe, expect, it } from 'vitest'

import type { GeneratedMediaItem } from '../../types'
import { LogGeneratedMedia } from '../log-generated-media'

function renderMedia(items: GeneratedMediaItem[]) {
  const client = new QueryClient({
    defaultOptions: { queries: { retry: false } },
  })
  return render(
    <QueryClientProvider client={client}>
      <LogGeneratedMedia items={items} open />
    </QueryClientProvider>
  )
}

describe('LogGeneratedMedia layout', () => {
  it('renders a single video across the full width with a large preview frame', () => {
    const { container } = renderMedia([
      {
        type: 'video',
        url: 'https://api.lolicon.beer/v1/tasks/task_1/artifacts/video/content?access=token',
      },
    ])
    const video = container.querySelector('video')
    expect(video).not.toBeNull()
    expect(video?.parentElement).toHaveClass('aspect-video', 'min-h-64')
    const grid = video?.closest('.grid')
    expect(grid).toHaveClass('grid-cols-1')
    expect(grid).not.toHaveClass('md:grid-cols-3')
  })

  it('renders a single image across the full width with a large preview frame', () => {
    renderMedia([
      { type: 'image', url: 'https://cdn.example.com/result-1.png' },
    ])
    const img = screen.getByRole('img', { name: 'Image 1' })
    const frame = img.closest('a')?.parentElement
    expect(frame).toHaveClass('min-h-64')
    const grid = frame?.closest('.grid')
    expect(grid).toHaveClass('grid-cols-1')
    expect(grid).not.toHaveClass('md:grid-cols-3')
  })

  it('keeps a three-column grid for three or more image items', () => {
    renderMedia([
      { type: 'image', url: 'https://cdn.example.com/1.png' },
      { type: 'image', url: 'https://cdn.example.com/2.png' },
      { type: 'image', url: 'https://cdn.example.com/3.png' },
    ])
    const img = screen.getByRole('img', { name: 'Image 1' })
    const grid = img.closest('.grid')
    expect(grid).toHaveClass('md:grid-cols-3')
  })
})
