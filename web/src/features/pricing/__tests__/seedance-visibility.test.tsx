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
  RouterProvider,
} from '@tanstack/react-router'
import { act, render, screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import type { AxiosAdapter } from 'axios'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'

import { api } from '@/lib/api'

import { Pricing } from '../index'
import type { CatalogAvailabilityMap, PricingModel } from '../types'

const originalAdapter = api.defaults.adapter
const seedanceName = 'custom-seedance-video'
const now = new Date('2026-10-20T04:00:00Z')
let queryClient: QueryClient
let upstream: CatalogAvailabilityMap
let requestFails: boolean

const seedanceModel: PricingModel = {
  id: 1,
  model_name: seedanceName,
  quota_type: 1,
  model_ratio: 1,
  completion_ratio: 1,
  model_price: 0.2,
  enable_groups: ['default'],
  vendor_id: 1,
  tags: 'Seedance-only-tag',
  billing_plugin_variants: [
    {
      plugin_key: 'seedance-video',
      plugin_name: 'Seedance Unified Video',
      billing_expr: 'tier("base", u("count") * 0.2)',
      billing_usage_schema: { count: { type: 'number', unit: 'count' } },
    },
  ],
}

function catalog(
  status: 'available' | 'sold_out' | 'disabled',
  checkedAt = now.toISOString()
): CatalogAvailabilityMap {
  return { [seedanceName]: { status, checked_at: checkedAt } }
}

beforeEach(() => {
  vi.useFakeTimers({ toFake: ['Date'] })
  vi.setSystemTime(now)
  localStorage.clear()
  requestFails = false
  queryClient = new QueryClient({
    defaultOptions: {
      queries: { retry: false, gcTime: 0, staleTime: Infinity },
    },
  })
  queryClient.setQueryData(['status'], { system_name: 'Test Gateway' })
  queryClient.setQueryData(['notice'], { success: true, data: '' })
  queryClient.setQueryData(['perf-metrics-summary', 24], {
    success: true,
    data: { models: [] },
  })
  api.defaults.adapter = vi.fn<AxiosAdapter>(async (config) => {
    const isSeedance = config.url === '/api/pricing/seedance-availability'
    if (isSeedance && requestFails) throw new Error('Synthetic catalog failure')
    return {
      config,
      data: {
        success: true,
        data: { models: isSeedance ? upstream : [], groups: [] },
      },
      status: 200,
      statusText: 'OK',
      headers: {},
    }
  })
})

afterEach(() => {
  queryClient.clear()
  api.defaults.adapter = originalAdapter
  vi.useRealTimers()
  localStorage.clear()
})

async function renderPricing(
  availability: CatalogAvailabilityMap,
  view = 'card',
  extraModels: PricingModel[] = [],
  videoGroup = 'video'
) {
  upstream = availability
  queryClient.setQueryData(['pricing'], {
    success: true,
    data: [
      seedanceModel,
      {
        ...seedanceModel,
        id: 2,
        model_name: 'normal-model',
        vendor_id: undefined,
        tags: '',
        billing_plugin_variants: undefined,
      },
      ...extraModels,
    ],
    vendors: [{ id: 1, name: 'Seedance-only vendor' }],
    group_ratio: { default: 1, [videoGroup]: 1 },
    usable_group: {
      default: { desc: '', ratio: 1 },
      [videoGroup]: { desc: '', ratio: 1 },
    },
    supported_endpoint: {},
    auto_groups: [],
  })
  queryClient.setQueryData(['pricing', 'seedance-availability'], {
    success: true,
    data: { models: availability },
  })
  queryClient.setQueryData(['pricing', 'yuanliu-availability'], {
    success: true,
    data: { models: {} },
  })
  const root = createRootRoute()
  const router = createRouter({
    routeTree: root.addChildren([
      createRoute({
        getParentRoute: () => root,
        path: '/pricing/',
        component: Pricing,
      }),
      ...['/', '/dashboard', '/rankings', '/about', '/sign-in', '/sign-up'].map(
        (path) =>
          createRoute({
            getParentRoute: () => root,
            path,
            component: () => null,
          })
      ),
    ]),
    history: createMemoryHistory({
      initialEntries: [`/pricing/?view=${view}`],
    }),
  })
  render(
    <QueryClientProvider client={queryClient}>
      <RouterProvider router={router} />
    </QueryClientProvider>
  )
  await screen.findByRole('heading', { name: 'Model Square' })
}

it.each(
  ['card', 'table'].flatMap((view) =>
    ['video', '\u89c6\u9891\u5206\u7ec4', '\u8996\u983b\u5206\u7d44'].map(
      (group) => ({ view, group })
    )
  )
)(
  'groups only the selected $group list by plugin in $view view',
  async ({ view, group }) => {
    const videoModel = (id: number, name: string): PricingModel => ({
      id,
      model_name: name,
      quota_type: 1,
      model_ratio: 0,
      completion_ratio: 0,
      model_price: 1,
      enable_groups: [group],
      supported_endpoint_types: ['openai'],
    })
    const aurora = { key: 'aurora', name: 'Aurora Studio' }
    const aural = { key: 'aural', name: 'Aural Video' }
    const zongheng = { key: 'seedance-video', name: '\u7eb5\u6a2avideo' }
    await renderPricing(
      catalog('disabled'),
      view,
      [
        {
          ...videoModel(3, 'aurora-motion'),
          video_plugins: { [group]: [aurora] },
        },
        {
          ...videoModel(4, 'aural-motion'),
          video_plugins: { [group]: [aural] },
        },
        videoModel(5, 'native-motion'),
        {
          ...videoModel(6, 'shared-motion'),
          video_plugins: { [group]: [aurora, aural] },
        },
        {
          ...videoModel(7, 'zongheng-motion'),
          video_plugins: { [group]: [zongheng] },
        },
      ],
      group
    )

    expect(
      screen.queryByRole('heading', { name: aurora.name })
    ).not.toBeInTheDocument()
    const user = userEvent.setup()
    const filters = within(screen.getByRole('complementary'))
    await user.click(filters.getByTitle(group))

    for (const [name, initial] of [
      [aural.name, '1-A'],
      [aurora.name, '2-A'],
      [zongheng.name, '3-\u7eb5'],
    ]) {
      const heading = await screen.findByRole('heading', { name })
      expect(heading.textContent).toBe(initial)
      expect(heading).not.toHaveAttribute('title')
    }
    expect(screen.getAllByText('shared-motion')).toHaveLength(1)
    expect(screen.getByText('native-motion')).toBeVisible()
    expect(screen.getByText('zongheng-motion')).toBeVisible()
    expect(screen.queryByText('normal-model')).not.toBeInTheDocument()

    await user.click(filters.getByTitle('All Groups'))
    expect(await screen.findByText('normal-model')).toBeVisible()
    expect(
      screen.queryByRole('heading', { name: aurora.name })
    ).not.toBeInTheDocument()
  }
)

async function reload(availability: CatalogAvailabilityMap) {
  upstream = availability
  await act(async () => {
    await queryClient.refetchQueries({
      queryKey: ['pricing', 'seedance-availability'],
      exact: true,
    })
  })
}

describe.each(['card', 'table'])('%s Seedance visibility', (view) => {
  it.each(['disabled', 'sold_out'] as const)(
    'hides models with a fresh %s status from counts and filters and restores them on refresh',
    async (status) => {
      await renderPricing(catalog(status), view)
      expect(screen.queryByText(seedanceName)).toBeNull()
      expect(screen.getByText('normal-model')).toBeVisible()
      const main = screen.getByRole('main')
      expect(
        within(main).getByText('model').previousElementSibling
      ).toHaveTextContent('1')
      expect(
        within(screen.getByTitle('All Vendors')).getByText('1')
      ).toBeVisible()
      expect(
        screen.queryByRole('button', { name: /Seedance-only vendor/ })
      ).toBeNull()
      expect(
        screen.queryByRole('button', { name: /seedance-only-tag/i })
      ).toBeNull()
      expect(
        screen.queryByLabelText(
          'Seedance catalog status: Upstream temporarily unavailable'
        )
      ).toBeNull()
      upstream = catalog('available')
      await userEvent.setup().click(
        screen.getByRole('button', {
          name: 'Reload upstream status from gateway',
        })
      )
      expect(await screen.findByText(seedanceName)).toBeVisible()
      expect(
        within(main).getByText('models').previousElementSibling
      ).toHaveTextContent('2')
    }
  )
})

it.each([
  ['no catalog entry', {}],
  [
    'expired status',
    catalog('disabled', new Date(now.getTime() - 180001).toISOString()),
  ],
] as const)(
  'keeps Seedance visible with a %s as unknown',
  async (_case, availability) => {
    await renderPricing(availability)
    expect(await screen.findByText(seedanceName)).toBeVisible()
    expect(
      within(screen.getByRole('main')).getByText('models')
        .previousElementSibling
    ).toHaveTextContent('2')
    expect(
      within(screen.getByTitle('All Vendors')).getByText('2')
    ).toBeVisible()
    expect(
      screen.getByRole('button', { name: /Seedance-only vendor/ })
    ).toBeVisible()
    expect(
      screen.getByRole('button', { name: /seedance-only-tag/i })
    ).toBeVisible()
    expect(
      screen.getByLabelText('Seedance catalog status: Unknown')
    ).toBeVisible()
  }
)

it('keeps Seedance visible as unknown when the catalog query fails', async () => {
  await renderPricing(catalog('disabled'))
  requestFails = true
  await reload(upstream)
  expect(await screen.findByText(seedanceName)).toBeVisible()
  expect(
    within(screen.getByRole('main')).getByText('models').previousElementSibling
  ).toHaveTextContent('2')
  expect(
    screen.getByRole('button', { name: /Seedance-only vendor/ })
  ).toBeVisible()
  expect(
    screen.getByLabelText('Seedance catalog status: Unknown')
  ).toBeVisible()
})

it('closes selected Seedance details when unavailable without reopening them after recovery', async () => {
  await renderPricing(catalog('available'))
  const card = screen
    .getByRole('heading', { name: seedanceName })
    .closest('[data-slot="card"]')
  if (!(card instanceof HTMLElement)) {
    throw new Error('Missing Seedance model card')
  }
  await userEvent
    .setup()
    .click(within(card).getByRole('button', { name: 'Details' }))
  expect(
    await screen.findByRole('dialog', { name: seedanceName })
  ).toBeVisible()
  await reload(catalog('disabled'))
  await waitFor(() =>
    expect(screen.queryByRole('dialog', { name: seedanceName })).toBeNull()
  )
  expect(screen.queryByText(seedanceName)).toBeNull()
  await reload(catalog('available'))
  expect(await screen.findByText(seedanceName)).toBeVisible()
  expect(screen.queryByRole('dialog', { name: seedanceName })).toBeNull()
})
