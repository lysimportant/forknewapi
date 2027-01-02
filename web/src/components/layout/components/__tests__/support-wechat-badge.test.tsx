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
import { act, render, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import i18n from 'i18next'
import { afterEach, describe, expect, it } from 'vitest'

import { TooltipProvider } from '@/components/ui/tooltip'
import zhCN from '@/i18n/locales/zh.json'

import { SUPPORT_WECHAT_ID, SupportWeChatBadge } from '../support-wechat-badge'

afterEach(async () => {
  i18n.removeResourceBundle('zhCN', 'translation')
  await act(async () => {
    await i18n.changeLanguage('en')
  })
})

function renderBadge() {
  return render(
    <TooltipProvider>
      <SupportWeChatBadge />
    </TooltipProvider>
  )
}

describe('SupportWeChatBadge', () => {
  it('renders localized label for en and zhCN and marks decorative icon aria-hidden', async () => {
    i18n.addResourceBundle('zhCN', 'translation', zhCN.translation, true, true)
    renderBadge()

    const enButton = screen.getByRole('button', {
      name: `Customer Service WeChat: ${SUPPORT_WECHAT_ID}`,
    })
    expect(enButton).toBeInTheDocument()
    const icon = enButton.querySelector('svg[role="img"]')
    expect(icon).toHaveAttribute('aria-hidden', 'true')

    await act(async () => {
      await i18n.changeLanguage('zhCN')
    })

    expect(
      screen.getByRole('button', {
        name: `客服微信：${SUPPORT_WECHAT_ID}`,
      })
    ).toBeInTheDocument()
  })

  it('copies the customer service WeChat ID to clipboard on click', async () => {
    const user = userEvent.setup()
    renderBadge()

    await user.click(
      screen.getByRole('button', {
        name: `Customer Service WeChat: ${SUPPORT_WECHAT_ID}`,
      })
    )

    expect(await navigator.clipboard.readText()).toBe(SUPPORT_WECHAT_ID)
  })
})
