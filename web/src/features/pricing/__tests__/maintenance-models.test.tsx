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
import { render, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import i18next from 'i18next'
import { describe, expect, it, vi } from 'vitest'

import { ModelCard } from '../components/model-card'
import type { PricingModel } from '../types'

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

describe('maintenance models', () => {
  it('shows maintenance badge to everyone and toggle button only to admins', async () => {
    const onToggleMaintenance = vi.fn()
    const onToggleRecommend = vi.fn()
    const client = new QueryClient({
      defaultOptions: { queries: { retry: false } },
    })

    const { rerender } = render(
      <QueryClientProvider client={client}>
        <ModelCard
          model={pricingModel('demo-video', { maintenance: true })}
          isAdmin={false}
          onToggleRecommend={onToggleRecommend}
          onToggleMaintenance={onToggleMaintenance}
          onClick={() => {}}
        />
      </QueryClientProvider>
    )

    expect(
      screen.getByText(i18next.t('(Under Maintenance)'))
    ).toBeInTheDocument()
    expect(
      screen.queryByRole('button', {
        name: /Put model under maintenance|Exit maintenance mode/i,
      })
    ).not.toBeInTheDocument()

    rerender(
      <QueryClientProvider client={client}>
        <ModelCard
          model={pricingModel('demo-video', { maintenance: false })}
          isAdmin
          onToggleRecommend={onToggleRecommend}
          onToggleMaintenance={onToggleMaintenance}
          onClick={() => {}}
        />
      </QueryClientProvider>
    )

    const enterBtn = screen.getByRole('button', {
      name: i18next.t('Put model under maintenance'),
    })
    expect(enterBtn).toHaveAttribute('aria-pressed', 'false')
    await userEvent.setup().click(enterBtn)
    expect(onToggleMaintenance).toHaveBeenCalledWith('demo-video', true)

    rerender(
      <QueryClientProvider client={client}>
        <ModelCard
          model={pricingModel('demo-video', { maintenance: true })}
          isAdmin
          onToggleRecommend={onToggleRecommend}
          onToggleMaintenance={onToggleMaintenance}
          onClick={() => {}}
        />
      </QueryClientProvider>
    )

    const exitBtn = screen.getByRole('button', {
      name: i18next.t('Exit maintenance mode'),
    })
    expect(exitBtn).toHaveAttribute('aria-pressed', 'true')
  })
})
