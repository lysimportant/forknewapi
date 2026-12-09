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
import { render, screen, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import i18next from 'i18next'
import { describe, expect, it, vi } from 'vitest'

import { ModelCard } from '../components/model-card'
import { ModelCardGrid } from '../components/model-card-grid'
import { SORT_OPTIONS } from '../constants'
import { sortModels } from '../lib/filters'
import type { PricingModel } from '../types'

vi.mock('../components/model-details-charts', () => ({
  LatencyTrendChart: () => null,
  UptimeTrendChart: () => null,
}))

function pricingModel(
  modelName: string,
  overrides: Partial<PricingModel> = {}
): PricingModel {
  return {
    id: 1,
    model_name: modelName,
    quota_type: 1,
    model_ratio: 0,
    completion_ratio: 1,
    model_price: 1,
    enable_groups: ['default'],
    ...overrides,
  }
}

describe('recommended models', () => {
  it('pins recommended models first while keeping relative recommended order', () => {
    const models = [
      pricingModel('alpha-normal'),
      pricingModel('beta-rec', { recommended: true, recommended_order: 1 }),
      pricingModel('gamma-normal'),
      pricingModel('zeta-rec-first', {
        recommended: true,
        recommended_order: 0,
      }),
    ]
    expect(
      sortModels(models, SORT_OPTIONS.NAME).map((m) => m.model_name)
    ).toEqual([
      'zeta-rec-first',
      'beta-rec',
      'alpha-normal',
      'gamma-normal',
    ])
  })

  it('shows the recommend button only to admins and renders highlighted badge for recommended models', async () => {
    const onToggleRecommend = vi.fn()
    const client = new QueryClient({
      defaultOptions: { queries: { retry: false } },
    })

    const { rerender } = render(
      <QueryClientProvider client={client}>
        <ModelCard
          model={pricingModel('demo-video', { recommended: true })}
          isAdmin={false}
          onToggleRecommend={onToggleRecommend}
          onClick={() => {}}
        />
      </QueryClientProvider>
    )

    expect(screen.getByText('Priority Recommended')).toBeInTheDocument()
    expect(
      screen.queryByRole('button', { name: /Recommend|Remove recommendation/i })
    ).not.toBeInTheDocument()

    rerender(
      <QueryClientProvider client={client}>
        <ModelCard
          model={pricingModel('demo-video', { recommended: false })}
          isAdmin={true}
          onToggleRecommend={onToggleRecommend}
          onClick={() => {}}
        />
      </QueryClientProvider>
    )

    const btn = screen.getByRole('button', {
      name: i18next.t('Recommend and pin to top'),
    })
    await userEvent.setup().click(btn)
    expect(onToggleRecommend).toHaveBeenCalledWith('demo-video', true)
  })

  it('pins only recommended models at top without pulling their plugin groups ahead of other plugins', () => {
    const client = new QueryClient({
      defaultOptions: { queries: { retry: false } },
    })
    const models = [
      pricingModel('a-ling-normal', {
        video_plugins: {
          video: [{ key: 'lingdong-video', name: '灵动视频' }],
        },
        enable_groups: ['video'],
      }),
      pricingModel('z-v6-normal', {
        video_plugins: {
          video: [{ key: 'v6k-video', name: 'V6K 视频' }],
        },
        enable_groups: ['video'],
      }),
      pricingModel('z-v6-rec', {
        recommended: true,
        recommended_order: 0,
        video_plugins: {
          video: [{ key: 'v6k-video', name: 'V6K 视频' }],
        },
        enable_groups: ['video'],
      }),
    ]

    render(
      <QueryClientProvider client={client}>
        <ModelCardGrid
          models={sortModels(models, SORT_OPTIONS.NAME)}
          groupByVideoPlugin
          selectedGroup='video'
          onModelClick={() => {}}
        />
      </QueryClientProvider>
    )

    const headings = screen.getAllByRole('heading', { level: 2 })
    expect(headings.map((h) => h.textContent)).toEqual([
      'Priority Recommended',
      '1-灵',
      '2-V',
    ])

    const recSection = headings[0].closest('section')!
    expect(within(recSection).getByText('z-v6-rec')).toBeInTheDocument()
    expect(within(recSection).queryByText('z-v6-normal')).not.toBeInTheDocument()
  })
})
