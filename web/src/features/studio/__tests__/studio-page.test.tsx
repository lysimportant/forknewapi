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
import { act, cleanup, fireEvent, render, screen } from '@testing-library/react'
import { afterEach, describe, expect, it, vi } from 'vitest'

import { api } from '@/lib/api'
import { MANJU_CANVAS_URL } from '@/lib/constants'
import { ROLE } from '@/lib/roles'
import { STATUS_QUERY_KEY } from '@/lib/status-query'
import { useAuthStore } from '@/stores/auth-store'

import { StudioPage } from '..'
import { isStudioTool, type StudioTool } from '../tools'

const callbackURL = new URL('/v1/auth/newapi/callback', MANJU_CANVAS_URL)
const studioOrigin = callbackURL.origin
const state = 'studio-fixture-state'
const requestToken = 'studio-fixture-request-token'
const studioLinks = [
  ['canvas', 'Manju Canvas', '/?embed=1'],
  ['image', 'Image Studio', '/studio?view=image&embed=1'],
  ['video', 'Video Studio', '/studio?view=video&embed=1'],
] as const

function renderStudio(tool: StudioTool = 'canvas', admin = '') {
  const client = new QueryClient({
    defaultOptions: { queries: { retry: false } },
  })
  client.setQueryData(STATUS_QUERY_KEY, { SidebarModulesAdmin: admin })
  const view = render(
    <QueryClientProvider client={client}>
      <StudioPage tool={tool} />
    </QueryClientProvider>
  )
  return { ...view, client }
}

function canvasFrame() {
  return screen.getByTitle<HTMLIFrameElement>('Manju Canvas')
}

function receiptURL(
  path = '/api/canvas/authorize',
  origin = window.location.origin
) {
  const url = new URL(path, origin)
  url.searchParams.set('redirect_uri', callbackURL.href)
  url.searchParams.set('state', state)
  return url
}

function approvalURL() {
  const url = new URL(callbackURL)
  url.searchParams.set('state', state)
  url.searchParams.set('code', 'studio-fixture-code')
  return url
}

function mockStudioWindow(frame: HTMLIFrameElement) {
  const location = { href: frame.src, replace: vi.fn() }
  const postMessage = vi.fn()
  Object.defineProperty(frame, 'contentWindow', {
    value: { location, postMessage },
    configurable: true,
  })
  return { location, postMessage }
}

function sendStudioMessage(
  frame: HTMLIFrameElement,
  data: unknown,
  origin = studioOrigin
) {
  const event = new MessageEvent('message', { data, origin })
  Object.defineProperty(event, 'source', { value: frame.contentWindow })
  fireEvent(window, event)
}

function loadReceipt(
  frame: HTMLIFrameElement,
  options: { url?: URL; markup?: string; requestLogin?: boolean } = {}
) {
  const url = options.url ?? receiptURL()
  const markup =
    options.markup ??
    `<main id="canvas-embedded-authorization" data-request-token="${requestToken}"></main>`
  const { location } = mockStudioWindow(frame)
  if (options.requestLogin !== false) {
    sendStudioMessage(frame, { type: 'canvas:login-required' })
    location.replace.mockClear()
    fireEvent.load(frame)
  }
  const receipt = new DOMParser().parseFromString(markup, 'text/html')
  Object.defineProperty(receipt, 'URL', { value: url.href })
  location.href = url.href
  Object.defineProperty(frame, 'contentDocument', {
    value: receipt,
    configurable: true,
  })
  fireEvent.load(frame)
  return location
}

afterEach(() => {
  cleanup()
  useAuthStore.getState().auth.reset('idle')
  vi.useRealTimers()
})

describe('studio layout and access', () => {
  it.each(studioLinks)(
    'embeds %s in the available main area with bounded permissions',
    (tool, title, next) => {
      renderStudio(tool)

      const main = screen.getByRole('main', { name: title })
      const frame = screen.getByTitle<HTMLIFrameElement>(title)
      expect(main).toHaveClass('min-h-0', 'flex-1', 'overflow-hidden')
      expect(main).toContainElement(frame)
      expect(frame).toHaveClass('size-full', 'block')
      expect(frame).toHaveAttribute(
        'sandbox',
        'allow-scripts allow-same-origin allow-downloads allow-forms'
      )
      expect(frame).toHaveAttribute('referrerpolicy', 'no-referrer')
      expect(frame).toHaveAttribute('allowfullscreen')
      expect(frame.src).toBe(new URL(next, MANJU_CANVAS_URL).href)
      expect(screen.getByRole('status')).toHaveTextContent('Loading...')
    }
  )

  it.each([
    'other',
    '../canvas',
    'https://example.invalid/',
    '__proto__',
    'constructor',
  ])('rejects the unsupported tool %s', (tool) =>
    expect(isStudioTool(tool)).toBe(false)
  )

  it('omits the frame when the administrators disable the individual module', () => {
    renderStudio('image', '{"chat":{"imageStudio":false}}')
    expect(screen.getByText('Unauthorized Access')).toBeVisible()
    expect(screen.queryByTitle('Image Studio')).toBeNull()
  })

  it('omits the frame when the user disables the chat group', () => {
    useAuthStore.getState().auth.setUser({
      id: 1,
      username: 'studio-fixture',
      role: ROLE.USER,
      sidebar_modules: '{"chat":{"enabled":false}}',
    })
    renderStudio('video')
    expect(screen.getByText('Unauthorized Access')).toBeVisible()
    expect(screen.queryByTitle('Video Studio')).toBeNull()
  })
})

describe('studio iframe messages', () => {
  it.each(studioLinks)(
    'starts login for %s once even if the initial load arrives first',
    (tool, title, next) => {
      renderStudio(tool)
      const frame = screen.getByTitle<HTMLIFrameElement>(title)
      const { location } = mockStudioWindow(frame)
      const post = vi
        .spyOn(api, 'post')
        .mockRejectedValue(new Error('unexpected request'))
      fireEvent.load(frame)

      sendStudioMessage(frame, { type: 'canvas:login-required' })
      sendStudioMessage(frame, { type: 'canvas:login-required' })

      expect(location.replace).toHaveBeenCalledTimes(1)
      const start = new URL(location.replace.mock.calls[0][0])
      expect(start.origin).toBe(studioOrigin)
      expect(start.pathname).toBe('/v1/auth/newapi/start')
      expect([...start.searchParams]).toEqual([['next', next]])
      expect(post).not.toHaveBeenCalled()
    }
  )

  it('answers identity only for the exact origin, active window, and message shape', () => {
    useAuthStore.getState().auth.setUser({
      id: 123,
      username: 'studio-fixture',
      role: ROLE.USER,
    })
    renderStudio()
    const frame = canvasFrame()
    const { postMessage } = mockStudioWindow(frame)
    const otherFrame = document.createElement('iframe')
    const otherWindow = mockStudioWindow(otherFrame)

    sendStudioMessage(
      frame,
      { type: 'canvas:identify' },
      `${studioOrigin}.example.invalid`
    )
    sendStudioMessage(otherFrame, { type: 'canvas:identify' })
    sendStudioMessage(frame, { type: 'canvas:identify', userId: 'ignored' })
    sendStudioMessage(frame, 'canvas:identify')
    expect(postMessage).not.toHaveBeenCalled()
    expect(otherWindow.postMessage).not.toHaveBeenCalled()

    sendStudioMessage(frame, { type: 'canvas:identify' })
    expect(postMessage).toHaveBeenCalledExactlyOnceWith(
      { type: 'newapi:identity', userId: '123' },
      studioOrigin
    )
  })

  it('ignores unrelated signals and reveals the workspace only after trusted ready', () => {
    renderStudio()
    const frame = canvasFrame()
    const { location } = mockStudioWindow(frame)
    const otherFrame = document.createElement('iframe')
    mockStudioWindow(otherFrame)
    sendStudioMessage(
      frame,
      { type: 'canvas:login-required' },
      'https://example.invalid'
    )
    sendStudioMessage(otherFrame, { type: 'canvas:error' })
    sendStudioMessage(frame, { type: 'canvas:ready', unexpected: true })
    fireEvent.load(frame)

    expect(location.replace).not.toHaveBeenCalled()
    expect(screen.getByRole('status')).toBeInTheDocument()

    sendStudioMessage(frame, { type: 'canvas:ready' })
    expect(screen.queryByRole('status')).toBeNull()
    expect(frame).toHaveAttribute('tabindex', '0')
  })

  it('offers a fresh frame when the studio reports an error', () => {
    renderStudio()
    const original = canvasFrame()
    mockStudioWindow(original)
    sendStudioMessage(original, { type: 'canvas:error' })
    fireEvent.click(screen.getByRole('button', { name: 'Retry' }))

    const fresh = canvasFrame()
    mockStudioWindow(fresh)
    sendStudioMessage(original, { type: 'canvas:ready' })
    expect(fresh).not.toBe(original)
    expect(screen.getByRole('status')).toBeInTheDocument()
  })
})

describe('studio authorization', () => {
  it('does not approve a receipt until the current workspace requests login', () => {
    const post = vi
      .spyOn(api, 'post')
      .mockRejectedValue(new Error('unexpected request'))
    renderStudio()
    const location = loadReceipt(canvasFrame(), { requestLogin: false })

    expect(post).not.toHaveBeenCalled()
    expect(location.replace).not.toHaveBeenCalled()
    expect(screen.getByRole('status')).toBeInTheDocument()
  })

  it('approves the exact receipt once and replaces only the emitting iframe', async () => {
    const callback = approvalURL()
    const post = vi.spyOn(api, 'post').mockResolvedValue({
      data: { success: true, data: { redirect_uri: callback.href } },
    })
    renderStudio()
    const frame = canvasFrame()
    let location: ReturnType<typeof loadReceipt> | undefined

    await act(async () => {
      location = loadReceipt(frame)
      fireEvent.load(frame)
    })

    expect(post).toHaveBeenCalledExactlyOnceWith(
      '/api/canvas/authorize',
      { request_token: requestToken },
      expect.objectContaining({
        singleUseAuthorization: true,
        skipErrorHandler: true,
      })
    )
    expect(location?.replace).toHaveBeenCalledExactlyOnceWith(callback.href)
    expect(screen.getByRole('status')).toBeInTheDocument()

    fireEvent.load(frame)
    expect(screen.getByRole('status')).toBeInTheDocument()
    sendStudioMessage(frame, { type: 'canvas:ready' })
    expect(screen.queryByRole('status')).toBeNull()
    expect(canvasFrame()).toBe(frame)
    expect(frame).toHaveAttribute('tabindex', '0')
    expect(post).toHaveBeenCalledTimes(1)
  })

  it('requires a manual retry if the workspace asks for login again after the callback', async () => {
    const post = vi.spyOn(api, 'post').mockResolvedValue({
      data: { success: true, data: { redirect_uri: approvalURL().href } },
    })
    renderStudio()
    const frame = canvasFrame()
    await act(async () => {
      loadReceipt(frame)
    })
    const replace = frame.contentWindow?.location.replace
    sendStudioMessage(frame, { type: 'canvas:login-required' })

    expect(post).toHaveBeenCalledTimes(1)
    expect(replace).toHaveBeenCalledExactlyOnceWith(approvalURL().href)
    expect(screen.getByRole('button', { name: 'Retry' })).toBeVisible()
  })

  it.each([
    [
      'another origin',
      () => receiptURL('/api/canvas/authorize', 'https://example.invalid'),
      false,
    ],
    [
      'a different path',
      () => receiptURL('/api/canvas/authorize/extra'),
      false,
    ],
    [
      'an untrusted redirect',
      () => {
        const url = receiptURL()
        url.searchParams.set('redirect_uri', 'https://example.invalid/callback')
        return url
      },
      true,
    ],
    [
      'a missing state',
      () => {
        const url = receiptURL()
        url.searchParams.delete('state')
        return url
      },
      true,
    ],
    [
      'an explicit prompt',
      () => {
        const url = receiptURL()
        url.searchParams.set('prompt', 'select_account')
        return url
      },
      true,
    ],
  ] as const)(
    'does not send a token from a receipt with %s',
    (_, makeUrl, isLocalReceipt) => {
      const post = vi
        .spyOn(api, 'post')
        .mockRejectedValue(new Error('unexpected request'))
      renderStudio()
      const location = loadReceipt(canvasFrame(), { url: makeUrl() })

      expect(post).not.toHaveBeenCalled()
      expect(location.replace).not.toHaveBeenCalled()
      if (isLocalReceipt) {
        expect(screen.getByText('Failed to load')).toBeVisible()
      } else {
        expect(screen.getByRole('status')).toBeInTheDocument()
      }
    }
  )

  it('does not approve scripts even with matching receipt metadata', () => {
    const post = vi
      .spyOn(api, 'post')
      .mockRejectedValue(new Error('unexpected request'))
    renderStudio()
    loadReceipt(canvasFrame(), {
      markup: `<main id="canvas-embedded-authorization" data-request-token="${requestToken}"></main><script type="application/json">{}</script>`,
    })
    expect(post).not.toHaveBeenCalled()
    expect(screen.getByRole('button', { name: 'Retry' })).toBeVisible()
  })

  it.each([
    [
      'changed state',
      () => {
        const url = approvalURL()
        url.searchParams.set('state', 'different-state')
        return url
      },
    ],
    [
      'missing code',
      () => {
        const url = approvalURL()
        url.searchParams.delete('code')
        return url
      },
    ],
    ['different callback path', () => new URL('/elsewhere', callbackURL)],
    [
      'different callback origin',
      () =>
        new URL(
          `${approvalURL().pathname}${approvalURL().search}`,
          'https://example.invalid'
        ),
    ],
  ] as const)('rejects an approval with %s', async (_, makeUrl) => {
    vi.spyOn(api, 'post').mockResolvedValue({
      data: { success: true, data: { redirect_uri: makeUrl().href } },
    })
    renderStudio()
    let location: ReturnType<typeof loadReceipt> | undefined
    await act(async () => {
      location = loadReceipt(canvasFrame())
    })

    expect(location?.replace).not.toHaveBeenCalled()
    expect(screen.getByRole('button', { name: 'Retry' })).toBeVisible()
  })

  it('requires manual retry after rejection and opens a fresh start iframe', async () => {
    const post = vi.spyOn(api, 'post').mockRejectedValue(new Error('rejected'))
    renderStudio()
    const original = canvasFrame()
    await act(async () => {
      loadReceipt(original)
    })
    expect(post).toHaveBeenCalledTimes(1)
    expect(screen.queryByTitle('Manju Canvas')).toBeNull()

    fireEvent.click(screen.getByRole('button', { name: 'Retry' }))

    expect(canvasFrame()).not.toBe(original)
    expect(canvasFrame().src).toBe(original.src)
    expect(post).toHaveBeenCalledTimes(1)
  })

  it('aborts a timed-out approval and discards a late response', async () => {
    vi.useFakeTimers()
    let resolveApproval!: (response: { data: unknown }) => void
    const approval = new Promise<{ data: unknown }>((resolve) => {
      resolveApproval = resolve
    })
    const post = vi.spyOn(api, 'post').mockReturnValue(approval)
    renderStudio()
    const location = loadReceipt(canvasFrame())
    act(() => vi.advanceTimersByTime(30_000))

    expect(post.mock.calls[0][2]?.signal?.aborted).toBe(true)
    expect(screen.getByRole('button', { name: 'Retry' })).toBeVisible()

    await act(async () =>
      resolveApproval({
        data: { success: true, data: { redirect_uri: approvalURL().href } },
      })
    )
    expect(location.replace).not.toHaveBeenCalled()
    expect(post).toHaveBeenCalledTimes(1)
  })

  it('discards an approval after switching to a different studio tool', async () => {
    let resolveApproval!: (response: { data: unknown }) => void
    const approval = new Promise<{ data: unknown }>((resolve) => {
      resolveApproval = resolve
    })
    const post = vi.spyOn(api, 'post').mockReturnValue(approval)
    const { client, rerender } = renderStudio()
    const frame = canvasFrame()
    const location = loadReceipt(frame)

    rerender(
      <QueryClientProvider client={client}>
        <StudioPage tool='video' />
      </QueryClientProvider>
    )

    expect(frame).not.toBeInTheDocument()
    expect(post.mock.calls[0][2]?.signal?.aborted).toBe(true)

    await act(async () => {
      resolveApproval({
        data: { success: true, data: { redirect_uri: approvalURL().href } },
      })
    })
    expect(location.replace).not.toHaveBeenCalled()
    expect(screen.getByTitle('Video Studio')).toBeInTheDocument()
    expect(post).toHaveBeenCalledTimes(1)
  })
})
