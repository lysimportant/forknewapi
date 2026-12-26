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
import { useQuery } from '@tanstack/react-query'
import { useNavigate } from '@tanstack/react-router'
import {
  useCallback,
  useEffectEvent,
  useLayoutEffect,
  useRef,
  useState,
} from 'react'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'

import {
  WebPreview,
  WebPreviewBody,
} from '@/components/ai-elements/web-preview'
import { ErrorState } from '@/components/error-state'
import { Main } from '@/components/layout/components/main'
import { LoadingState } from '@/components/loading-state'
import { useIsSidebarModuleVisible } from '@/hooks/use-sidebar-config'
import { api } from '@/lib/api'
import { MANJU_CANVAS_URL } from '@/lib/constants'
import { statusQueryOptions } from '@/lib/status-query'
import { useAuthStore } from '@/stores/auth-store'

import {
  readStudioAuthorization,
  readStudioCallback,
  STUDIO_AUTHORIZE_PATH,
} from './authorization'
import { STUDIO_TOOLS, type StudioPath, type StudioTool } from './tools'

type AttemptPhase =
  | 'workspace'
  | 'awaiting-receipt'
  | 'authorizing'
  | 'callback'
  | 'ready'
  | 'failed'
type AuthorizationResponse = {
  success?: boolean
  data?: { redirect_uri?: unknown }
}

const AUTHORIZATION_TIMEOUT = 30_000
const STUDIO_ORIGIN = new URL(MANJU_CANVAS_URL).origin

export function StudioPage(props: { tool: StudioTool }) {
  const { t } = useTranslation()
  const statusQuery = useQuery(statusQueryOptions)
  const status = statusQuery.data
  const visible = useIsSidebarModuleVisible(`/studio/${props.tool}`)
  const title = t(STUDIO_TOOLS[props.tool].title)
  const [attempt, setAttempt] = useState(0)

  return (
    <Main aria-labelledby='studio-title'>
      <h1 className='sr-only' id='studio-title'>
        {title}
      </h1>
      {!status && statusQuery.isFetching && <LoadingState className='flex-1' />}
      {!status && !statusQuery.isFetching && (
        <ErrorState
          title={t('Failed to load')}
          onRetry={() => void statusQuery.refetch()}
        />
      )}
      {status && !visible && <ErrorState title={t('Unauthorized Access')} />}
      {status && visible && (
        <StudioFrame
          key={`${props.tool}:${attempt}`}
          title={title}
          next={STUDIO_TOOLS[props.tool].next}
          onRetry={() => setAttempt((current) => current + 1)}
        />
      )}
    </Main>
  )
}

function StudioFrame(props: {
  title: string
  next: StudioPath
  onRetry: () => void
}) {
  const { t } = useTranslation()
  const navigate = useNavigate()
  const walletVisible = useIsSidebarModuleVisible('/wallet')
  const frameRef = useRef<HTMLIFrameElement>(null)
  const previewRef = useRef<HTMLDivElement>(null)
  const restoreViewport = useRef<(() => void) | null>(null)
  const phase = useRef<AttemptPhase>('workspace')
  const authorizationStarted = useRef(false)
  const request = useRef<AbortController | null>(null)
  const [result, setResult] = useState<'loading' | 'ready' | 'failed'>(
    'loading'
  )
  const next = props.next
  const source = new URL(next, MANJU_CANVAS_URL).href

  const setViewportExpanded = useCallback((expanded: boolean) => {
    const frame = frameRef.current
    const frameWindow = frame?.contentWindow
    const frameHadFocus = document.activeElement === frame

    if (expanded) {
      const preview = previewRef.current
      if (
        !preview ||
        !frameWindow ||
        phase.current !== 'ready' ||
        restoreViewport.current
      ) {
        return false
      }

      preview.setAttribute('data-expanded', '')
      // The top layer escapes the outlet's transform and clipping without moving the iframe.
      if (typeof preview.showPopover === 'function') {
        try {
          preview.setAttribute('popover', 'manual')
          preview.showPopover()
        } catch {
          preview.removeAttribute('popover')
        }
      }

      const rootStyle = document.documentElement.style
      const overflow = rootStyle.getPropertyValue('overflow-y')
      const priority = rootStyle.getPropertyPriority('overflow-y')
      rootStyle.setProperty('overflow-y', 'hidden', 'important')
      restoreViewport.current = () => {
        preview.removeAttribute('popover')
        preview.removeAttribute('data-expanded')
        rootStyle.setProperty('overflow-y', overflow, priority)
      }
    } else {
      if (!restoreViewport.current) return false
      restoreViewport.current()
      restoreViewport.current = null
    }

    if (
      frame &&
      document.activeElement !== frame &&
      (expanded || frameHadFocus)
    ) {
      frame.focus({ preventScroll: true })
    }
    frameWindow?.postMessage(
      { type: expanded ? 'newapi:expanded' : 'newapi:restored' },
      STUDIO_ORIGIN
    )
    return true
  }, [])

  const fail = useCallback(() => {
    setViewportExpanded(false)
    phase.current = 'failed'
    request.current?.abort()
    setResult('failed')
  }, [setViewportExpanded])

  const openWallet = useEffectEvent(() => {
    setViewportExpanded(false)
    if (walletVisible) {
      void navigate({ to: '/wallet' })
    } else {
      toast.error(t('Unauthorized Access'))
    }
  })

  useLayoutEffect(() => {
    let timeout = window.setTimeout(fail, AUTHORIZATION_TIMEOUT)

    function onKeyDown(event: KeyboardEvent) {
      if (
        event.defaultPrevented ||
        event.isComposing ||
        event.shiftKey ||
        event.altKey ||
        event.metaKey
      ) {
        return
      }
      if (event.key === 'Enter' && event.ctrlKey) {
        if (
          restoreViewport.current ||
          (!event.repeat && setViewportExpanded(true))
        ) {
          event.preventDefault()
          event.stopPropagation()
        }
      } else if (
        event.key === 'Escape' &&
        !event.ctrlKey &&
        !event.repeat &&
        setViewportExpanded(false)
      ) {
        event.preventDefault()
        event.stopPropagation()
      }
    }

    function onMessage(event: MessageEvent<unknown>) {
      const frameWindow = frameRef.current?.contentWindow
      const data = event.data
      if (
        !frameWindow ||
        event.source !== frameWindow ||
        event.origin !== STUDIO_ORIGIN ||
        phase.current === 'failed' ||
        !data ||
        typeof data !== 'object' ||
        Object.getPrototypeOf(data) !== Object.prototype ||
        !('type' in data)
      ) {
        return
      }
      const fields = Object.keys(data)
      if (fields.length !== 1 || fields[0] !== 'type') return

      if (data.type === 'canvas:identify') {
        const id = useAuthStore.getState().auth.user?.id
        if (typeof id === 'number' && Number.isSafeInteger(id) && id > 0) {
          frameWindow.postMessage(
            { type: 'newapi:identity', userId: String(id) },
            STUDIO_ORIGIN
          )
        }
      } else if (data.type === 'canvas:ready') {
        if (phase.current === 'workspace' || phase.current === 'callback') {
          window.clearTimeout(timeout)
          phase.current = 'ready'
          setResult('ready')
        } else if (phase.current === 'ready' && restoreViewport.current) {
          frameWindow.postMessage({ type: 'newapi:expanded' }, STUDIO_ORIGIN)
        }
      } else if (
        data.type === 'canvas:expand' ||
        data.type === 'canvas:restore'
      ) {
        setViewportExpanded(data.type === 'canvas:expand')
      } else if (data.type === 'canvas:open-wallet') {
        if (phase.current === 'ready') openWallet()
      } else if (data.type === 'canvas:error') {
        window.clearTimeout(timeout)
        fail()
      } else if (data.type === 'canvas:login-required') {
        if (authorizationStarted.current) {
          if (phase.current === 'callback' || phase.current === 'ready') {
            window.clearTimeout(timeout)
            fail()
          }
          return
        }

        authorizationStarted.current = true
        setViewportExpanded(false)
        phase.current = 'awaiting-receipt'
        window.clearTimeout(timeout)
        timeout = window.setTimeout(fail, AUTHORIZATION_TIMEOUT)
        setResult('loading')
        const start = new URL('/v1/auth/newapi/start', MANJU_CANVAS_URL)
        start.searchParams.set('next', next)
        try {
          frameWindow.location.replace(start.href)
        } catch {
          fail()
        }
      }
    }

    window.addEventListener('keydown', onKeyDown, true)
    window.addEventListener('message', onMessage)
    return () => {
      window.removeEventListener('keydown', onKeyDown, true)
      window.removeEventListener('message', onMessage)
      window.clearTimeout(timeout)
      request.current?.abort()
      restoreViewport.current?.()
      restoreViewport.current = null
    }
  }, [fail, next, setViewportExpanded])

  async function onFrameLoad(event: React.SyntheticEvent<HTMLIFrameElement>) {
    const frame = event.currentTarget
    if (frame !== frameRef.current) return
    if (phase.current === 'ready') setViewportExpanded(false)
    if (phase.current !== 'awaiting-receipt') return

    // Loading the original workspace and requesting login can arrive in either order.
    const receipt = frame.contentDocument
    if (!receipt) return
    const url = new URL(receipt.URL)
    if (
      url.origin !== window.location.origin ||
      url.pathname !== STUDIO_AUTHORIZE_PATH
    ) {
      return
    }
    phase.current = 'authorizing'

    const controller = new AbortController()
    request.current = controller
    try {
      const frameWindow = frame.contentWindow
      const authorization = readStudioAuthorization(receipt, url)
      if (!frameWindow || !authorization) {
        throw new Error('Invalid Studio receipt')
      }

      const session = useAuthStore.getState().auth.session?.sid
      const { data } = await api.post<AuthorizationResponse>(
        STUDIO_AUTHORIZE_PATH,
        { request_token: authorization.requestToken },
        {
          singleUseAuthorization: true,
          skipErrorHandler: true,
          signal: controller.signal,
        }
      )
      if (controller.signal.aborted || frame !== frameRef.current) return

      const callback =
        data?.success === true &&
        readStudioCallback(data.data?.redirect_uri, authorization.state)
      if (
        !callback ||
        useAuthStore.getState().auth.session?.sid !== session ||
        frame.contentDocument !== authorization.receipt ||
        frameWindow.location.href !== authorization.receiptURL
      ) {
        throw new Error('Invalid Studio callback')
      }

      phase.current = 'callback'
      frameWindow.location.replace(callback)
    } catch {
      if (controller.signal.aborted) return
      fail()
    }
  }

  if (result === 'failed') {
    return <ErrorState title={t('Failed to load')} onRetry={props.onRetry} />
  }

  return (
    <WebPreview
      ref={previewRef}
      data-slot='studio-preview'
      className='relative min-h-0 flex-1 overflow-hidden rounded-none border-0 data-expanded:fixed data-expanded:inset-0 data-expanded:z-[2147483647] data-expanded:m-0 data-expanded:max-h-none data-expanded:max-w-none data-expanded:overscroll-contain'
    >
      <WebPreviewBody
        ref={frameRef}
        title={props.title}
        src={source}
        className='block'
        sandbox='allow-scripts allow-same-origin allow-downloads allow-forms'
        referrerPolicy='no-referrer'
        allowFullScreen
        tabIndex={result === 'ready' ? 0 : -1}
        onLoad={onFrameLoad}
      />
      {result === 'loading' && (
        <div
          role='status'
          className='bg-background absolute inset-0 grid place-items-center'
        >
          <LoadingState />
        </div>
      )}
    </WebPreview>
  )
}
