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
import { RefreshCw, X } from 'lucide-react'
import { useCallback, useEffect, useId, useRef, useState } from 'react'
import { useTranslation } from 'react-i18next'

import { Button } from '@/components/ui/button'

const DISMISSED_BUILD_STORAGE_KEY = 'newapi:dismissed-build-id'
const DEFAULT_POLL_INTERVAL_MS = 60_000
const DEFAULT_MIN_CHECK_INTERVAL_MS = 10_000
const CHUNK_LOAD_ERROR_PATTERN =
  /ChunkLoadError|Loading chunk [\w-]+ failed|Failed to fetch dynamically imported module|Importing a module script failed|error loading dynamically imported module|Unable to preload CSS/i

function isChunkLoadError(error: unknown): boolean {
  if (!error) return false
  let name = ''
  let message = ''
  if (typeof error === 'string') {
    message = error
  } else if (typeof error === 'object') {
    if ('name' in error && typeof error.name === 'string') name = error.name
    if ('message' in error && typeof error.message === 'string') {
      message = error.message
    }
  }
  return name === 'ChunkLoadError' || CHUNK_LOAD_ERROR_PATTERN.test(message)
}

function readDismissedBuildId(): string | null {
  try {
    return window.sessionStorage.getItem(DISMISSED_BUILD_STORAGE_KEY)
  } catch {
    return null
  }
}

function writeDismissedBuildId(buildId: string): void {
  try {
    window.sessionStorage.setItem(DISMISSED_BUILD_STORAGE_KEY, buildId)
  } catch {
    // Ignore restricted storage contexts.
  }
}

export interface AppUpdatePromptProps {
  currentBuildId?: string
  pollIntervalMs?: number
  minCheckIntervalMs?: number
  onReload?: () => void
}

export function AppUpdatePrompt(props: AppUpdatePromptProps) {
  const { t } = useTranslation()
  const titleId = useId()
  const descId = useId()
  const currentBuildId =
    props.currentBuildId ??
    (typeof __APP_BUILD_ID__ === 'string' ? __APP_BUILD_ID__ : 'dev')
  const pollIntervalMs = props.pollIntervalMs ?? DEFAULT_POLL_INTERVAL_MS
  const minCheckIntervalMs =
    props.minCheckIntervalMs ?? DEFAULT_MIN_CHECK_INTERVAL_MS
  const onReloadRef = useRef(props.onReload)
  onReloadRef.current = props.onReload

  const [availableVersion, setAvailableVersion] = useState<string | null>(null)
  const [urgent, setUrgent] = useState(false)

  useEffect(() => {
    if (!currentBuildId || currentBuildId === 'dev') return

    let active = true
    let inFlight = false
    let lastCheckedAt = -Infinity

    const checkVersion = async () => {
      if (!active || inFlight) return
      if (document.visibilityState === 'hidden' || !navigator.onLine) return
      const now = Date.now()
      if (now - lastCheckedAt < minCheckIntervalMs) return
      lastCheckedAt = now
      inFlight = true
      try {
        const res = await fetch(`/version.json?t=${now}`, {
          cache: 'no-store',
        })
        if (!res.ok) return
        const data = (await res.json()) as { buildId?: unknown }
        const remoteBuildId =
          typeof data?.buildId === 'string' ? data.buildId.trim() : ''
        if (!active || !remoteBuildId || remoteBuildId === currentBuildId) {
          return
        }
        if (readDismissedBuildId() === remoteBuildId) return
        setAvailableVersion(remoteBuildId)
      } catch {
        // Silent failure: version checks must not disturb normal browsing.
      } finally {
        inFlight = false
      }
    }

    const triggerUrgent = () => {
      if (!active) return
      setUrgent(true)
      setAvailableVersion((prev) => prev ?? 'chunk-outdated')
    }

    const onWindowError = (event: ErrorEvent) => {
      if (isChunkLoadError(event.error) || isChunkLoadError(event.message)) {
        triggerUrgent()
      }
    }

    const onUnhandledRejection = (event: PromiseRejectionEvent) => {
      if (isChunkLoadError(event.reason)) {
        triggerUrgent()
      }
    }

    const onVisibilityOrFocus = () => {
      if (document.visibilityState === 'visible' && navigator.onLine) {
        void checkVersion()
      }
    }

    const timer = window.setInterval(() => {
      void checkVersion()
    }, pollIntervalMs)

    document.addEventListener('visibilitychange', onVisibilityOrFocus)
    window.addEventListener('focus', onVisibilityOrFocus)
    window.addEventListener('online', onVisibilityOrFocus)
    window.addEventListener('error', onWindowError)
    window.addEventListener('unhandledrejection', onUnhandledRejection)

    return () => {
      active = false
      window.clearInterval(timer)
      document.removeEventListener('visibilitychange', onVisibilityOrFocus)
      window.removeEventListener('focus', onVisibilityOrFocus)
      window.removeEventListener('online', onVisibilityOrFocus)
      window.removeEventListener('error', onWindowError)
      window.removeEventListener('unhandledrejection', onUnhandledRejection)
    }
  }, [currentBuildId, minCheckIntervalMs, pollIntervalMs])

  const handleDismiss = useCallback(() => {
    if (!urgent && availableVersion) {
      writeDismissedBuildId(availableVersion)
    }
    setUrgent(false)
    setAvailableVersion(null)
  }, [availableVersion, urgent])

  const handleRefresh = useCallback(() => {
    if (onReloadRef.current) {
      onReloadRef.current()
      return
    }
    window.location.reload()
  }, [])

  if (!availableVersion && !urgent) return null

  if (urgent) {
    return (
      <div className='fixed inset-0 z-50 flex items-center justify-center bg-black/50 p-4'>
        <div
          role='alertdialog'
          aria-modal='true'
          aria-labelledby={titleId}
          aria-describedby={descId}
          className='bg-popover text-popover-foreground w-full max-w-sm rounded-xl border p-5 shadow-xl'
        >
          <div className='flex items-center gap-2'>
            <RefreshCw aria-hidden className='text-primary size-4 shrink-0' />
            <h2 id={titleId} className='text-sm font-semibold'>
              {t('Page resources updated')}
            </h2>
          </div>
          <p id={descId} className='text-muted-foreground mt-2 text-xs leading-5'>
            {t(
              'The site was recently updated and current page assets are outdated. Refresh the page to continue.'
            )}
          </p>
          <div className='mt-4 flex items-center justify-end gap-2'>
            <Button type='button' variant='outline' size='sm' onClick={handleDismiss}>
              {t('Close')}
            </Button>
            <Button type='button' size='sm' onClick={handleRefresh}>
              <RefreshCw aria-hidden className='size-3.5' />
              {t('Refresh now')}
            </Button>
          </div>
        </div>
      </div>
    )
  }

  return (
    <div
      role='dialog'
      aria-modal='false'
      aria-labelledby={titleId}
      aria-describedby={descId}
      className='bg-popover/95 text-popover-foreground fixed right-4 bottom-4 z-50 w-[340px] max-w-[calc(100vw-2rem)] rounded-xl border p-4 shadow-lg backdrop-blur'
    >
      <div className='flex items-start justify-between gap-2'>
        <div className='flex min-w-0 items-center gap-2'>
          <RefreshCw aria-hidden className='text-primary size-4 shrink-0' />
          <h2 id={titleId} className='text-sm font-semibold'>
            {t('New version available')}
          </h2>
        </div>
        <Button
          type='button'
          variant='ghost'
          size='icon'
          aria-label={t('Later')}
          className='size-6 shrink-0'
          onClick={handleDismiss}
        >
          <X aria-hidden className='size-3.5' />
        </Button>
      </div>
      <p id={descId} className='text-muted-foreground mt-1.5 text-xs leading-5'>
        {t(
          'The site has been updated. Refresh the page to load the latest version.'
        )}
      </p>
      <div className='mt-3 flex items-center justify-end gap-2'>
        <Button type='button' variant='outline' size='sm' onClick={handleDismiss}>
          {t('Later')}
        </Button>
        <Button type='button' size='sm' onClick={handleRefresh}>
          <RefreshCw aria-hidden className='size-3.5' />
          {t('Refresh now')}
        </Button>
      </div>
    </div>
  )
}
