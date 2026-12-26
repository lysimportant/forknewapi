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
import { act, cleanup, render, screen, waitFor } from '@testing-library/react'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'

import { api } from '@/lib/api'

import type { GeneratedMediaItem } from '../../types'
import { LogGeneratedMedia } from '../log-generated-media'

function renderMedia(items: GeneratedMediaItem[], open = true) {
  const client = new QueryClient({
    defaultOptions: { queries: { retry: false } },
  })
  const view = (isOpen: boolean) => (
    <QueryClientProvider client={client}>
      <LogGeneratedMedia items={items} open={isOpen} />
    </QueryClientProvider>
  )
  const rendered = render(view(open))
  return {
    ...rendered,
    setOpen: (isOpen: boolean) => rendered.rerender(view(isOpen)),
  }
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

describe('private generated image previews', () => {
  const mediaPath = '/api/log/media/0123456789abcdef0123456789abcdef'
  const privateImage: GeneratedMediaItem = { type: 'image', url: mediaPath }
  const createObjectURL = vi.fn(
    (_blob: Blob | MediaSource) => 'blob:private-preview'
  )
  const revokeObjectURL = vi.fn()

  beforeEach(() => {
    vi.stubGlobal(
      'URL',
      class extends URL {
        static createObjectURL = createObjectURL
        static revokeObjectURL = revokeObjectURL
      }
    )
  })

  afterEach(() => {
    cleanup()
    vi.restoreAllMocks()
    vi.unstubAllGlobals()
    createObjectURL.mockClear()
    revokeObjectURL.mockClear()
  })

  it('requests a Blob only while details are open and renders a temporary image URL', async () => {
    const image = new Blob(['fixture'], { type: 'image/png' })
    const get = vi.spyOn(api, 'get').mockResolvedValue({ data: image })
    const view = renderMedia([privateImage], false)
    expect(get).not.toHaveBeenCalled()

    view.setOpen(true)
    const preview = await screen.findByRole('img', { name: 'Image 1' })
    expect(get).toHaveBeenCalledWith(
      mediaPath,
      expect.objectContaining({
        responseType: 'blob',
        signal: expect.anything(),
      })
    )
    expect(createObjectURL).toHaveBeenCalledWith(image)
    expect(preview).toHaveAttribute('src', 'blob:private-preview')
    expect(screen.queryByRole('link')).not.toBeInTheDocument()
    expect(
      screen.queryByRole('button', { name: 'Copy link' })
    ).not.toBeInTheDocument()

    view.setOpen(false)
    expect(screen.queryByRole('img')).not.toBeInTheDocument()
    expect(revokeObjectURL).toHaveBeenCalledWith('blob:private-preview')
  })

  it('shows loading and aborts the pending request on close without exposing a late response', async () => {
    const image = new Blob(['fixture'], { type: 'image/webp' })
    let complete!: (response: { data: Blob }) => void
    const pending = new Promise<{ data: Blob }>((resolve) => {
      complete = resolve
    })
    const get = vi.spyOn(api, 'get').mockReturnValue(pending)
    const view = renderMedia([privateImage])
    expect(screen.getByRole('status')).toHaveTextContent('Loading...')
    const signal = get.mock.calls[0]?.[1]?.signal
    expect(signal?.aborted).toBe(false)

    view.setOpen(false)
    expect(signal?.aborted).toBe(true)
    await act(async () => complete({ data: image }))
    expect(createObjectURL).not.toHaveBeenCalled()
    expect(screen.queryByRole('img')).not.toBeInTheDocument()
  })

  it('ignores malformed private references and leaves external URLs outside the authenticated client', () => {
    const externalUrl = `https://cdn.example.test${mediaPath}`
    const get = vi
      .spyOn(api, 'get')
      .mockRejectedValue(new Error('Unexpected API request'))
    renderMedia([
      { type: 'image', url: `//cdn.example.test${mediaPath}` },
      { type: 'image', url: `${mediaPath}?extra=1` },
      { type: 'image', url: `${mediaPath}\n` },
      { type: 'image', url: '/api/log/media/0123456789ABCDEF0123456789ABCDEF' },
      { type: 'video', url: mediaPath },
      { type: 'image', url: externalUrl },
    ])

    const images = screen.getAllByRole('img')
    expect(images).toHaveLength(1)
    expect(images[0]).toHaveAttribute('src', externalUrl)
    expect(get).not.toHaveBeenCalled()
  })

  it('shows an unavailable preview for an expired or inaccessible image', async () => {
    vi.spyOn(api, 'get').mockRejectedValue({
      isAxiosError: true,
      response: { status: 404 },
    })
    renderMedia([privateImage])

    expect(await screen.findByRole('alert')).toHaveTextContent(
      'Preview unavailable'
    )
    expect(screen.queryByRole('img')).not.toBeInTheDocument()
    expect(createObjectURL).not.toHaveBeenCalled()
  })

  it('reports failed requests and refuses unsupported image MIME types', async () => {
    const get = vi.spyOn(api, 'get').mockRejectedValueOnce(new Error('offline'))
    get.mockResolvedValue({
      data: new Blob(['fixture'], { type: 'image/svg+xml' }),
    })
    const view = renderMedia([privateImage])
    expect(await screen.findByRole('alert')).toHaveTextContent(
      'Failed to load image'
    )

    view.setOpen(false)
    view.setOpen(true)
    await waitFor(() => expect(get).toHaveBeenCalledTimes(2))
    expect(await screen.findByRole('alert')).toHaveTextContent(
      'Failed to load image'
    )
    expect(createObjectURL).not.toHaveBeenCalled()
  })
})
