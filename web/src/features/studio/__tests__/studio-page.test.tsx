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
import {
  createMemoryHistory,
  createRootRoute,
  createRoute,
  createRouter,
  Outlet,
  RouterContextProvider,
  RouterProvider,
} from '@tanstack/react-router'
import { act, cleanup, fireEvent, render, screen } from '@testing-library/react'
import { Toaster } from 'sonner'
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
  const router = createRouter({
    routeTree: createRootRoute(),
    history: createMemoryHistory(),
  })
  return render(<StudioPage tool={tool} />, {
    wrapper: ({ children }) => (
      <QueryClientProvider client={client}>
        <RouterContextProvider router={router}>
          {children}
        </RouterContextProvider>
      </QueryClientProvider>
    ),
  })
}

function canvasFrame() {
  return screen.getByTitle<HTMLIFrameElement>('Manju Canvas')
}

async function renderStudioWithWallet(admin = '') {
  const client = new QueryClient({
    defaultOptions: { queries: { retry: false } },
  })
  client.setQueryData(STATUS_QUERY_KEY, { SidebarModulesAdmin: admin })
  const root = createRootRoute({
    component: () => (
      <>
        <Outlet />
        <Toaster />
      </>
    ),
  })
  const studio = createRoute({
    getParentRoute: () => root,
    path: '/studio/canvas',
    component: () => <StudioPage tool='canvas' />,
  })
  const wallet = createRoute({
    getParentRoute: () => root,
    path: '/wallet',
    component: () => <h1>Wallet destination</h1>,
  })
  const router = createRouter({
    routeTree: root.addChildren([studio, wallet]),
    history: createMemoryHistory({ initialEntries: ['/studio/canvas'] }),
  })
  render(
    <QueryClientProvider client={client}>
      <RouterProvider router={router} />
    </QueryClientProvider>
  )
  return {
    frame: await screen.findByTitle<HTMLIFrameElement>('Manju Canvas'),
    router,
  }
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
    value: {
      location,
      postMessage,
      document:
        frame.contentDocument ?? document.implementation.createHTMLDocument(),
      HTMLIFrameElement,
    },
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

describe('studio wallet navigation', () => {
  const openWallet = { type: 'canvas:open-wallet' }

  it.each([false, true])(
    'opens the site wallet from a ready workspace with expanded=%s',
    async (expanded) => {
      const { frame, router } = await renderStudioWithWallet()
      const { location, postMessage } = mockStudioWindow(frame)
      sendStudioMessage(frame, { type: 'canvas:ready' })
      if (expanded) {
        sendStudioMessage(frame, { type: 'canvas:expand' })
        expect(frame.closest('[data-expanded]')).toBeInTheDocument()
      }

      sendStudioMessage(frame, openWallet)

      if (expanded) {
        expect(postMessage).toHaveBeenLastCalledWith(
          { type: 'newapi:restored' },
          studioOrigin
        )
      }
      expect(
        await screen.findByRole('heading', { name: 'Wallet destination' })
      ).toBeVisible()
      expect(router.state.location.pathname).toBe('/wallet')
      expect(screen.queryByTitle('Manju Canvas')).toBeNull()
      expect(document.documentElement.style.overflowY).not.toBe('hidden')
      expect(location.replace).not.toHaveBeenCalled()
    }
  )

  it('keeps the studio open before the workspace is ready', async () => {
    const { frame, router } = await renderStudioWithWallet()
    const navigate = vi.spyOn(router, 'navigate')
    mockStudioWindow(frame)

    sendStudioMessage(frame, openWallet)

    expect(navigate).not.toHaveBeenCalled()
    expect(router.state.location.pathname).toBe('/studio/canvas')
    expect(screen.getByRole('status')).toBeInTheDocument()
  })

  it('requires the trusted origin, current frame and exact wallet message', async () => {
    const { frame, router } = await renderStudioWithWallet()
    const navigate = vi.spyOn(router, 'navigate')
    mockStudioWindow(frame)
    const other = document.createElement('iframe')
    mockStudioWindow(other)
    sendStudioMessage(frame, { type: 'canvas:ready' })

    sendStudioMessage(frame, openWallet, 'https://example.invalid')
    sendStudioMessage(other, openWallet)
    sendStudioMessage(frame, { ...openWallet, url: 'https://example.invalid' })

    expect(navigate).not.toHaveBeenCalled()
    expect(router.state.location.pathname).toBe('/studio/canvas')
    expect(frame).toBeVisible()
  })

  it('shows a translated hint when the wallet is hidden in expanded mode', async () => {
    const { frame, router } = await renderStudioWithWallet(
      '{"personal":{"topup":false}}'
    )
    mockStudioWindow(frame)
    sendStudioMessage(frame, { type: 'canvas:ready' })
    sendStudioMessage(frame, { type: 'canvas:expand' })
    expect(frame.closest('[data-expanded]')).toBeInTheDocument()

    sendStudioMessage(frame, openWallet)

    expect(await screen.findByText('Unauthorized Access')).toBeVisible()
    expect(router.state.location.pathname).toBe('/studio/canvas')
    expect(frame.closest('[data-expanded]')).toBeNull()
  })
})

describe('studio viewport expansion', () => {
  it('moves focus from the parent header to the iframe and consumes repeated shortcuts', () => {
    renderStudio()
    const frame = canvasFrame()
    const frameWindow = frame.contentWindow
    if (!frameWindow) throw new Error('Missing studio window')
    vi.spyOn(frameWindow, 'postMessage').mockImplementation(() => undefined)
    const onKeyDown = vi.fn()
    render(
      <button type='button' onKeyDown={onKeyDown}>
        Console menu
      </button>
    )
    const headerButton = screen.getByRole('button', { name: 'Console menu' })
    sendStudioMessage(frame, { type: 'canvas:ready' })
    headerButton.focus()

    fireEvent.keyDown(headerButton, { key: 'Enter', ctrlKey: true })
    expect(frame).toHaveFocus()

    onKeyDown.mockClear()
    for (const repeat of [false, true]) {
      const chord = new KeyboardEvent('keydown', {
        key: 'Enter',
        ctrlKey: true,
        repeat,
        bubbles: true,
        cancelable: true,
      })
      fireEvent(headerButton, chord)
      expect(chord.defaultPrevented).toBe(true)
    }
    expect(onKeyDown).not.toHaveBeenCalled()

    sendStudioMessage(frame, { type: 'canvas:restore' })
    expect(frame).toHaveFocus()
  })

  it.each(studioLinks)(
    'expands the ready %s frame with Ctrl+Enter and restores it with Escape',
    (tool, title) => {
      renderStudio(tool)
      const frame = screen.getByTitle<HTMLIFrameElement>(title)
      const { location, postMessage } = mockStudioWindow(frame)
      const source = frame.src
      const post = vi
        .spyOn(api, 'post')
        .mockRejectedValue(new Error('unexpected request'))
      sendStudioMessage(frame, { type: 'canvas:ready' })

      const expand = new KeyboardEvent('keydown', {
        key: 'Enter',
        ctrlKey: true,
        cancelable: true,
      })
      fireEvent(window, expand)

      expect(expand.defaultPrevented).toBe(true)
      expect(screen.getByTitle(title)).toBe(frame)
      expect(frame.closest('[data-expanded]')).toHaveClass(
        'data-expanded:fixed',
        'data-expanded:inset-0'
      )
      expect(document.documentElement.style.overflowY).toBe('hidden')
      expect(postMessage).toHaveBeenCalledExactlyOnceWith(
        { type: 'newapi:expanded' },
        studioOrigin
      )

      fireEvent.keyDown(window, { key: 'Enter', ctrlKey: true })
      fireEvent.keyDown(window, { key: 'Escape', ctrlKey: true })
      expect(postMessage).toHaveBeenCalledTimes(1)

      const restore = new KeyboardEvent('keydown', {
        key: 'Escape',
        cancelable: true,
      })
      fireEvent(window, restore)
      expect(restore.defaultPrevented).toBe(true)
      expect(screen.getByTitle(title)).toBe(frame)
      expect(frame.closest('[data-expanded]')).toBeNull()
      expect(frame.src).toBe(source)
      expect(location.replace).not.toHaveBeenCalled()
      expect(post).not.toHaveBeenCalled()
      expect(postMessage).toHaveBeenCalledTimes(2)
      expect(postMessage).toHaveBeenLastCalledWith(
        { type: 'newapi:restored' },
        studioOrigin
      )
    }
  )

  it('ignores shortcuts before ready, during composition, with extra modifiers or on repeats', () => {
    renderStudio()
    const frame = canvasFrame()
    const { postMessage } = mockStudioWindow(frame)
    fireEvent.keyDown(window, { key: 'Enter', ctrlKey: true })
    sendStudioMessage(frame, { type: 'canvas:expand' })
    expect(postMessage).not.toHaveBeenCalled()

    sendStudioMessage(frame, { type: 'canvas:ready' })
    for (const modifiers of [
      { shiftKey: true },
      { altKey: true },
      { metaKey: true },
      { repeat: true },
      { isComposing: true },
    ]) {
      fireEvent.keyDown(window, { key: 'Enter', ctrlKey: true, ...modifiers })
    }
    fireEvent.keyDown(window, { key: 'Enter' })
    expect(frame.closest('[data-expanded]')).toBeNull()
    expect(postMessage).not.toHaveBeenCalled()
  })

  it('honors only messages from the trusted origin and current window with the exact shape', () => {
    renderStudio()
    const frame = canvasFrame()
    const { postMessage } = mockStudioWindow(frame)
    const other = document.createElement('iframe')
    const otherWindow = mockStudioWindow(other)
    sendStudioMessage(frame, { type: 'canvas:ready' })

    sendStudioMessage(
      frame,
      { type: 'canvas:expand' },
      'https://example.invalid'
    )
    sendStudioMessage(other, { type: 'canvas:expand' })
    sendStudioMessage(frame, { type: 'canvas:expand', extra: true })
    expect(postMessage).not.toHaveBeenCalled()

    sendStudioMessage(frame, { type: 'canvas:expand' })
    sendStudioMessage(frame, { type: 'canvas:expand' })
    sendStudioMessage(other, { type: 'canvas:restore' })
    expect(frame.closest('[data-expanded]')).toBeInTheDocument()
    expect(postMessage).toHaveBeenCalledExactlyOnceWith(
      { type: 'newapi:expanded' },
      studioOrigin
    )

    sendStudioMessage(frame, { type: 'canvas:restore' })
    sendStudioMessage(frame, { type: 'canvas:restore' })
    expect(frame.closest('[data-expanded]')).toBeNull()
    expect(postMessage).toHaveBeenCalledTimes(2)
    expect(postMessage).toHaveBeenLastCalledWith(
      { type: 'newapi:restored' },
      studioOrigin
    )
    expect(otherWindow.postMessage).not.toHaveBeenCalled()
  })

  it('keeps the current iframe focused in the top layer and clears the popover on restore', () => {
    renderStudio()
    const frame = canvasFrame()
    const frameWindow = frame.contentWindow
    const preview = frame.closest<HTMLDivElement>(
      '[data-slot="studio-preview"]'
    )
    if (!preview || !frameWindow) throw new Error('Missing studio preview')
    const postMessage = vi
      .spyOn(frameWindow, 'postMessage')
      .mockImplementation(() => undefined)
    const showPopover = vi.fn()
    Object.defineProperty(preview, 'showPopover', { value: showPopover })
    sendStudioMessage(frame, { type: 'canvas:ready' })
    frame.focus()
    expect(frame).toHaveFocus()
    const focus = vi.spyOn(frame, 'focus')

    sendStudioMessage(frame, { type: 'canvas:expand' })
    expect(showPopover).toHaveBeenCalledTimes(1)
    expect(preview).toHaveAttribute('popover', 'manual')
    expect(frame).toHaveFocus()

    postMessage.mockClear()
    sendStudioMessage(frame, { type: 'canvas:ready' })
    expect(postMessage).toHaveBeenCalledExactlyOnceWith(
      { type: 'newapi:expanded' },
      studioOrigin
    )

    sendStudioMessage(frame, { type: 'canvas:restore' })
    expect(preview).not.toHaveAttribute('popover')
    expect(canvasFrame()).toBe(frame)
    expect(frame).toHaveFocus()
    expect(focus).not.toHaveBeenCalled()
  })

  it.each(['tool change', 'failure', 'navigation', 'unmount'] as const)(
    'cleans up expanded layout and the prior scroll style on %s',
    (reason) => {
      const { rerender, unmount } = renderStudio()
      const frame = canvasFrame()
      const { postMessage } = mockStudioWindow(frame)
      const rootStyle = document.documentElement.style
      rootStyle.setProperty('overflow-y', 'auto', 'important')
      try {
        sendStudioMessage(frame, { type: 'canvas:ready' })
        sendStudioMessage(frame, { type: 'canvas:expand' })
        expect(rootStyle.getPropertyValue('overflow-y')).toBe('hidden')

        if (reason === 'tool change') {
          rerender(<StudioPage tool='image' />)
          expect(
            screen.getByTitle('Image Studio').closest('[data-expanded]')
          ).toBeNull()
        } else if (reason === 'failure') {
          sendStudioMessage(frame, { type: 'canvas:error' })
          expect(screen.getByRole('button', { name: 'Retry' })).toBeVisible()
        } else if (reason === 'navigation') {
          fireEvent.load(frame)
          expect(canvasFrame()).toBe(frame)
        } else {
          unmount()
        }

        expect(frame.closest('[data-expanded]')).toBeNull()
        expect(rootStyle.getPropertyValue('overflow-y')).toBe('auto')
        expect(rootStyle.getPropertyPriority('overflow-y')).toBe('important')
        sendStudioMessage(frame, { type: 'canvas:restore' })
        expect(postMessage).toHaveBeenCalledTimes(
          reason === 'navigation' || reason === 'failure' ? 2 : 1
        )
      } finally {
        rootStyle.removeProperty('overflow-y')
      }
    }
  )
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
    const { rerender } = renderStudio()
    const frame = canvasFrame()
    const location = loadReceipt(frame)

    rerender(<StudioPage tool='video' />)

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
