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
import { useCallback, useLayoutEffect, useRef, useState } from 'react'
import { useTranslation } from 'react-i18next'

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
  const frameRef = useRef<HTMLIFrameElement>(null)
  const phase = useRef<AttemptPhase>('workspace')
  const authorizationStarted = useRef(false)
  const request = useRef<AbortController | null>(null)
  const [result, setResult] = useState<'loading' | 'ready' | 'failed'>(
    'loading'
  )
  const next = props.next
  const source = new URL(next, MANJU_CANVAS_URL).href

  const fail = useCallback(() => {
    phase.current = 'failed'
    request.current?.abort()
    setResult('failed')
  }, [])

  useLayoutEffect(() => {
    let timeout = window.setTimeout(fail, AUTHORIZATION_TIMEOUT)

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
        }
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

    window.addEventListener('message', onMessage)
    return () => {
      window.removeEventListener('message', onMessage)
      window.clearTimeout(timeout)
      request.current?.abort()
    }
  }, [fail, next])

  async function onFrameLoad(event: React.SyntheticEvent<HTMLIFrameElement>) {
    const frame = event.currentTarget
    if (phase.current !== 'awaiting-receipt' || frame !== frameRef.current) {
      return
    }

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
    <WebPreview className='relative min-h-0 flex-1 overflow-hidden rounded-none border-0'>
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
