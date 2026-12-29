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
import { act, fireEvent, render, screen } from '@testing-library/react'
import i18next from 'i18next'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'

import { AppUpdatePrompt } from '../app-update-prompt'

describe('AppUpdatePrompt', () => {
  beforeEach(() => {
    window.sessionStorage.clear()
    vi.useFakeTimers()
    vi.spyOn(document, 'visibilityState', 'get').mockReturnValue('visible')
    vi.spyOn(navigator, 'onLine', 'get').mockReturnValue(true)
  })

  afterEach(() => {
    vi.useRealTimers()
    vi.restoreAllMocks()
    window.sessionStorage.clear()
  })

  it('stays hidden when server buildId matches current buildId', async () => {
    const fetchMock = vi
      .spyOn(globalThis, 'fetch')
      .mockResolvedValue(Response.json({ buildId: 'build-v1' }))

    render(<AppUpdatePrompt currentBuildId='build-v1' pollIntervalMs={5_000} />)

    await act(async () => {
      await vi.advanceTimersByTimeAsync(5_000)
    })

    expect(fetchMock).toHaveBeenCalledTimes(1)
    expect(screen.queryByRole('dialog')).not.toBeInTheDocument()
  })

  it('shows non-blocking bottom-right dialog for new version, supports dismiss, re-opens for newer version, and calls onReload', async () => {
    let remoteBuild = 'build-v2'
    vi.spyOn(globalThis, 'fetch').mockImplementation(async () =>
      Response.json({ buildId: remoteBuild })
    )
    const onReload = vi.fn()

    render(
      <AppUpdatePrompt
        currentBuildId='build-v1'
        pollIntervalMs={5_000}
        minCheckIntervalMs={1_000}
        onReload={onReload}
      />
    )

    await act(async () => {
      await vi.advanceTimersByTimeAsync(5_000)
    })

    const dialog = screen.getByRole('dialog', {
      name: i18next.t('New version available'),
    })
    expect(dialog).toHaveAttribute('aria-modal', 'false')

    fireEvent.click(
      screen.getAllByRole('button', { name: i18next.t('Later') })[1]
    )
    expect(screen.queryByRole('dialog')).not.toBeInTheDocument()
    expect(window.sessionStorage.getItem('newapi:dismissed-build-id')).toBe(
      'build-v2'
    )

    // Same dismissed version stays hidden on focus check.
    await act(async () => {
      await vi.advanceTimersByTimeAsync(1_500)
      window.dispatchEvent(new Event('focus'))
      await Promise.resolve()
    })
    expect(screen.queryByRole('dialog')).not.toBeInTheDocument()

    // Newer version re-opens dialog.
    remoteBuild = 'build-v3'
    await act(async () => {
      await vi.advanceTimersByTimeAsync(5_000)
    })
    expect(
      screen.getByRole('dialog', { name: i18next.t('New version available') })
    ).toBeInTheDocument()

    fireEvent.click(
      screen.getByRole('button', { name: i18next.t('Refresh now') })
    )
    expect(onReload).toHaveBeenCalledTimes(1)
  })

  it('escalates to urgent centered alertdialog on chunk load errors even after dismissal', async () => {
    window.sessionStorage.setItem('newapi:dismissed-build-id', 'build-v2')
    vi.spyOn(globalThis, 'fetch').mockResolvedValue(
      Response.json({ buildId: 'build-v2' })
    )

    render(<AppUpdatePrompt currentBuildId='build-v1' pollIntervalMs={5_000} />)

    await act(async () => {
      const event = new Event('unhandledrejection') as PromiseRejectionEvent
      Object.defineProperty(event, 'reason', {
        value: new Error('Failed to fetch dynamically imported module'),
      })
      window.dispatchEvent(event)
    })

    const alertDialog = screen.getByRole('alertdialog', {
      name: i18next.t('Page resources updated'),
    })
    expect(alertDialog).toHaveAttribute('aria-modal', 'true')
  })
})
