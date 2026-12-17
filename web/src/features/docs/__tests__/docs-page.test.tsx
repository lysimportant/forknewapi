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
  RouterProvider,
  createMemoryHistory,
  createRootRoute,
  createRoute,
  createRouter,
} from '@tanstack/react-router'
import { cleanup, render, renderHook, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import type { ReactNode } from 'react'
import { afterEach, describe, expect, it } from 'vitest'

import { useTopNavLinks } from '@/hooks/use-top-nav-links'

import { DocsPage } from '../index'

function createWrapper() {
  const client = new QueryClient({
    defaultOptions: { queries: { retry: false } },
  })
  return function Wrapper({ children }: { children: ReactNode }) {
    return (
      <QueryClientProvider client={client}>{children}</QueryClientProvider>
    )
  }
}

function renderDocsPage() {
  const queryClient = new QueryClient({
    defaultOptions: { queries: { retry: false } },
  })
  queryClient.setQueryData(['notice'], { success: true, data: '' })
  queryClient.setQueryData(['status'], {
    system_name: 'Example Gateway',
    register_enabled: true,
    docs_link: 'https://docs.example.com',
  })
  const rootRoute = createRootRoute()
  const stubPaths = [
    '/',
    '/dashboard',
    '/pricing',
    '/rankings',
    '/about',
    '/keys',
    '/sign-in',
    '/sign-up',
    '/api-service-agreement',
  ]
  const routeTree = rootRoute.addChildren([
    createRoute({
      getParentRoute: () => rootRoute,
      path: '/docs',
      component: DocsPage,
    }),
    ...stubPaths.map((path) =>
      createRoute({
        getParentRoute: () => rootRoute,
        path,
        component: () => null,
      })
    ),
  ])
  const router = createRouter({
    routeTree,
    history: createMemoryHistory({ initialEntries: ['/docs'] }),
  })
  return render(
    <QueryClientProvider client={queryClient}>
      <RouterProvider router={router} />
    </QueryClientProvider>
  )
}

afterEach(() => {
  cleanup()
})

describe('Integration Docs navigation and page', () => {
  it('routes top-nav Docs link internally to /docs instead of external URL', () => {
    const { result } = renderHook(() => useTopNavLinks(), {
      wrapper: createWrapper(),
    })
    const docsEntry = result.current.find((link) => link.href === '/docs')
    expect(docsEntry).toBeDefined()
    expect(docsEntry?.external).toBe(false)
  })

  it('renders unified video and image integration docs and switches tabs', async () => {
    const user = userEvent.setup()
    renderDocsPage()

    expect(
      await screen.findByRole('heading', { name: 'Integration Docs' })
    ).toBeInTheDocument()
    expect(screen.getAllByText('/v1/videos').length).toBeGreaterThan(0)
    expect(screen.getByText('reference_images')).toBeInTheDocument()

    await user.click(screen.getByRole('tab', { name: 'Image Generation' }))
    expect(
      (await screen.findAllByText('/v1/images/generations')).length
    ).toBeGreaterThan(0)
    expect(screen.getAllByText('/v1/images/edits').length).toBeGreaterThan(0)
  })
})
