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
  createRouter,
  RouterProvider,
} from '@tanstack/react-router'
import {
  cleanup,
  render,
  screen,
  waitFor,
  within,
} from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { afterEach, describe, expect, it, vi } from 'vitest'

import { SidebarProvider, SidebarTrigger } from '@/components/ui/sidebar'
import { LayoutProvider } from '@/context/layout-provider'
import { api } from '@/lib/api'
import { ROLE } from '@/lib/roles'
import { STATUS_QUERY_KEY } from '@/lib/status-query'
import { useAuthStore } from '@/stores/auth-store'

import { AppSidebar } from '../app-sidebar'

const CHECKIN_NAME = 'Daily Check-in'
const checkinStatus = {
  enabled: true,
  stats: {
    checked_in_today: false,
    total_checkins: 0,
    total_quota: 0,
    checkin_count: 0,
    records: [],
  },
}

let queryClient: QueryClient | undefined

afterEach(() => {
  cleanup()
  queryClient?.clear()
  useAuthStore.getState().auth.reset()
  vi.unstubAllGlobals()
  vi.restoreAllMocks()
})

async function renderSidebar({
  enabled = true,
  admin = '',
  personal = '',
  collapsed = false,
  mobile = false,
} = {}) {
  vi.stubGlobal('innerWidth', mobile ? 390 : 1440)
  useAuthStore.getState().auth.setUser({
    id: 1,
    username: 'checkin-fixture',
    role: ROLE.USER,
    sidebar_modules: personal,
  })
  const client = new QueryClient({
    defaultOptions: { queries: { retry: false } },
  })
  queryClient = client
  client.setQueryData(STATUS_QUERY_KEY, {
    checkin_enabled: enabled,
    SidebarModulesAdmin: admin,
  })
  let checkedIn = false
  const get = vi.spyOn(api, 'get').mockImplementation(async (url) => ({
    data: {
      success: true,
      data: url.startsWith('/api/user/checkin?')
        ? {
            ...checkinStatus,
            stats: { ...checkinStatus.stats, checked_in_today: checkedIn },
          }
        : [],
    },
  }))
  const post = vi.spyOn(api, 'post').mockImplementation(async () => {
    checkedIn = true
    return { data: { success: true, data: { quota_awarded: 1000 } } }
  })
  const router = createRouter({
    routeTree: createRootRoute({
      component: () => (
        <LayoutProvider>
          <SidebarProvider defaultOpen={!collapsed}>
            <SidebarTrigger />
            <AppSidebar />
            <main>Current page</main>
          </SidebarProvider>
        </LayoutProvider>
      ),
    }),
    history: createMemoryHistory({ initialEntries: ['/'] }),
  })
  await router.load()
  render(
    <QueryClientProvider client={client}>
      <RouterProvider router={router} />
    </QueryClientProvider>
  )
  return { get, post, router }
}

describe('daily check-in sidebar action', () => {
  it('follows Video Studio while the enabled calendar stays unloaded until opened', async () => {
    const { get } = await renderSidebar()
    const action = await screen.findByRole('button', { name: CHECKIN_NAME })
    const video = screen.getByRole('link', { name: 'Video Studio' })

    expect(video.closest('li')?.nextElementSibling).toContainElement(action)
    expect(action).toHaveAttribute('aria-haspopup', 'dialog')
    expect(action).toHaveAttribute('aria-expanded', 'false')
    expect(
      screen.queryByRole('dialog', { name: CHECKIN_NAME })
    ).not.toBeInTheDocument()
    expect(get).not.toHaveBeenCalledWith(
      expect.stringContaining('/api/user/checkin')
    )
  })

  it.each([
    { enabled: false },
    { admin: '{"chat":{"enabled":false}}' },
    { personal: '{"chat":{"enabled":false}}' },
  ])(
    'hides the action when check-in or the chat group is disabled (%j)',
    async (options) => {
      const { get } = await renderSidebar(options)
      expect(await screen.findByRole('main')).toBeInTheDocument()
      expect(
        screen.queryByRole('button', { name: CHECKIN_NAME })
      ).not.toBeInTheDocument()
      expect(get).not.toHaveBeenCalledWith(
        expect.stringContaining('/api/user/checkin')
      )
    }
  )

  it('completes check-in on the current page and reuses the calendar cache when reopened', async () => {
    const user = userEvent.setup()
    const { get, post, router } = await renderSidebar()
    const action = await screen.findByRole('button', { name: CHECKIN_NAME })
    await user.click(action)

    const dialog = await screen.findByRole('dialog', { name: CHECKIN_NAME })
    await user.click(
      await within(dialog).findByRole('button', { name: 'Check in now' })
    )
    expect(
      await within(dialog).findByRole('button', { name: 'Checked in' })
    ).toBeDisabled()
    expect(post).toHaveBeenCalledExactlyOnceWith('/api/user/checkin')
    expect(router.state.location.pathname).toBe('/')
    const countReads = () =>
      get.mock.calls.filter(([url]) => url.startsWith('/api/user/checkin?'))
        .length
    expect(countReads()).toBe(2)

    await user.click(within(dialog).getByRole('button', { name: 'Close' }))
    await waitFor(() =>
      expect(
        screen.queryByRole('dialog', { name: CHECKIN_NAME })
      ).not.toBeInTheDocument()
    )
    await waitFor(() => expect(action).toHaveFocus())
    await user.click(action)
    const reopened = await screen.findByRole('dialog', { name: CHECKIN_NAME })
    expect(
      await within(reopened).findByRole('button', { name: 'Checked in' })
    ).toBeDisabled()
    expect(countReads()).toBe(2)
  })

  it('opens from the collapsed rail by keyboard and returns focus after Escape', async () => {
    const user = userEvent.setup()
    await renderSidebar({ collapsed: true })
    const action = await screen.findByRole('button', { name: CHECKIN_NAME })
    action.focus()
    await user.keyboard('{Enter}')

    const dialog = await screen.findByRole('dialog', { name: CHECKIN_NAME })
    await within(dialog).findByRole('button', { name: 'Check in now' })
    await waitFor(() =>
      expect(dialog.contains(document.activeElement)).toBe(true)
    )
    await user.keyboard('{Escape}')
    await waitFor(() => expect(dialog).not.toBeInTheDocument())
    await waitFor(() => expect(action).toHaveFocus())
    expect(action).toHaveAttribute('aria-expanded', 'false')
  })

  it('closes the phone sidebar when opening check-in and restores focus to its toggle', async () => {
    const user = userEvent.setup()
    await renderSidebar({ mobile: true })
    const toggle = await screen.findByRole('button', { name: 'Toggle Sidebar' })
    await user.click(toggle)
    const sidebar = await screen.findByRole('dialog', { name: 'Sidebar' })
    await user.click(
      within(sidebar).getByRole('button', { name: CHECKIN_NAME })
    )

    const dialog = await screen.findByRole('dialog', { name: CHECKIN_NAME })
    await within(dialog).findByRole('button', { name: 'Check in now' })
    await waitFor(() => expect(sidebar).not.toBeInTheDocument())
    await user.click(within(dialog).getByRole('button', { name: 'Close' }))
    await waitFor(() => expect(dialog).not.toBeInTheDocument())
    await waitFor(() => expect(toggle).toHaveFocus())
  })
})
