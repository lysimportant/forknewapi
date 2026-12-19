import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { cleanup, render, renderHook, screen } from '@testing-library/react'
import type { ReactNode } from 'react'
import { afterEach, describe, expect, it } from 'vitest'

import { TopNav } from '@/components/layout/components/top-nav'
import { useSidebarConfig } from '@/hooks/use-sidebar-config'
import { useSidebarData } from '@/hooks/use-sidebar-data'
import { useTopNavLinks } from '@/hooks/use-top-nav-links'
import { MANJU_CANVAS_URL } from '@/lib/constants'

import { ManjuCanvasBanner } from '../components/manju-canvas-banners'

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
  it('顶部导航栏包含漫剧画布外链跳转并启用高亮特效标记', () => {
    const { result } = renderHook(() => useTopNavLinks(), {
      wrapper: createWrapper(),
    })
    const entry = result.current.find((link) => link.href === MANJU_CANVAS_URL)
    expect(entry).toBeDefined()
    expect(entry?.external).toBe(true)
    expect(entry?.highlight).toBe(true)
  })

  it('TopNav 渲染高亮外链时应用渐变文字与流光胶囊样式', () => {
    render(
      <TopNav
        links={[
          {
            title: '漫剧画布',
            href: MANJU_CANVAS_URL,
            external: true,
            highlight: true,
          },
        ]}
      />
    )
    const link = screen.getByRole('link', { name: '漫剧画布' })
    expect(link).toHaveClass('nav-manju-highlight')
    expect(link.querySelector('.nav-manju-gradient-text')).toHaveTextContent(
      '漫剧画布'
    )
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

  it('模型广场顶部扁平推广条正确链接至 love.lolicon.beer', () => {
    render(<ManjuCanvasBanner />)
    const links = screen.getAllByRole('link')
    expect(links).toHaveLength(1)
    expect(links[0]).toHaveAttribute('href', MANJU_CANVAS_URL)
    expect(links[0]).toHaveAttribute('target', '_blank')
    expect(links[0]).toHaveAttribute('rel', 'noopener noreferrer')
  })
})
