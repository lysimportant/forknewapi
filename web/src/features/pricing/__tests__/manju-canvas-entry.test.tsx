import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { cleanup, render, renderHook, screen } from '@testing-library/react'
import type { ReactNode } from 'react'
import { afterEach, describe, expect, it } from 'vitest'

import { useSidebarConfig } from '@/hooks/use-sidebar-config'
import { useSidebarData } from '@/hooks/use-sidebar-data'
import { useTopNavLinks } from '@/hooks/use-top-nav-links'
import { MANJU_CANVAS_URL } from '@/lib/constants'

import {
  ManjuCanvasLeftBanner,
  ManjuCanvasRightBanner,
} from '../components/manju-canvas-banners'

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

afterEach(() => {
  cleanup()
})

describe('Manju Canvas navigation & Model Square promo banners', () => {
  it('顶部导航栏包含漫剧画布外链跳转', () => {
    const { result } = renderHook(() => useTopNavLinks(), {
      wrapper: createWrapper(),
    })
    const entry = result.current.find((link) => link.href === MANJU_CANVAS_URL)
    expect(entry).toBeDefined()
    expect(entry?.external).toBe(true)
  })

  it('控制台左侧聊天分组包含漫剧画布外链且默认可见', () => {
    const { result } = renderHook(
      () => useSidebarConfig(useSidebarData().navGroups),
      { wrapper: createWrapper() }
    )
    const chatGroup = result.current.find((group) => group.id === 'chat')
    expect(chatGroup).toBeDefined()
    const item = chatGroup?.items.find(
      (entry) => 'url' in entry && entry.url === MANJU_CANVAS_URL
    )
    expect(item).toBeDefined()
    expect(item && 'external' in item ? item.external : false).toBe(true)
  })

  it('模型广场 PC 端左右推广卡片均正确链接至 love.lolicon.beer', () => {
    render(
      <div>
        <ManjuCanvasLeftBanner />
        <ManjuCanvasRightBanner />
      </div>
    )
    const links = screen.getAllByRole('link')
    expect(links).toHaveLength(2)
    for (const link of links) {
      expect(link).toHaveAttribute('href', MANJU_CANVAS_URL)
      expect(link).toHaveAttribute('target', '_blank')
      expect(link).toHaveAttribute('rel', 'noopener noreferrer')
    }
  })
})
