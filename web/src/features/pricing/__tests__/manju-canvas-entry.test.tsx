import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { cleanup, render, renderHook, screen } from '@testing-library/react'
import type { ReactNode } from 'react'
import { afterEach, describe, expect, it } from 'vitest'

import { TopNav } from '@/components/layout/components/top-nav'
import { useSidebarConfig } from '@/hooks/use-sidebar-config'
import { useSidebarData } from '@/hooks/use-sidebar-data'
import { useTopNavLinks } from '@/hooks/use-top-nav-links'
import { MANJU_CANVAS_URL } from '@/lib/constants'
import { ROLE } from '@/lib/roles'
import { STATUS_QUERY_KEY } from '@/lib/status-query'
import { useAuthStore } from '@/stores/auth-store'

import { ManjuCanvasBanner } from '../components/manju-canvas-banners'

function createWrapper(sidebarModulesAdmin = '') {
  const client = new QueryClient({
    defaultOptions: { queries: { retry: false } },
  })
  client.setQueryData(STATUS_QUERY_KEY, {
    SidebarModulesAdmin: sidebarModulesAdmin,
  })
  return function Wrapper({ children }: { children: ReactNode }) {
    return <QueryClientProvider client={client}>{children}</QueryClientProvider>
  }
}

afterEach(() => {
  cleanup()
  useAuthStore.getState().auth.reset()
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

  it.each([
    ['默认配置', ''],
    ['旧配置', '{"chat":{"enabled":true,"playground":true,"chat":true}}'],
  ])('控制台左侧聊天分组在%s下按顺序显示三个站内创作入口', (_, admin) => {
    const { result } = renderHook(
      () => useSidebarConfig(useSidebarData().navGroups),
      { wrapper: createWrapper(admin) }
    )
    const items =
      result.current.find((group) => group.id === 'chat')?.items ?? []
    const studioLinks = items.filter((item) => item.url?.startsWith('/studio/'))
    expect(studioLinks).toMatchObject([
      { title: 'Manju Canvas', url: '/studio/canvas' },
      { title: 'Image Studio', url: '/studio/image' },
      { title: 'Video Studio', url: '/studio/video' },
    ])
    expect(studioLinks.every((item) => !item.external)).toBe(true)
    expect(items.some((item) => item.url === MANJU_CANVAS_URL)).toBe(false)
  })

  it.each(['admin', 'user'] as const)(
    '%s 禁用聊天分组时隐藏所有创作入口',
    (source) => {
      const disabledChat = '{"chat":{"enabled":false}}'
      if (source === 'user') {
        useAuthStore.getState().auth.setUser({
          id: 1,
          username: 'sidebar-fixture',
          role: ROLE.USER,
          sidebar_modules: disabledChat,
        })
      }
      const { result } = renderHook(
        () => useSidebarConfig(useSidebarData().navGroups),
        { wrapper: createWrapper(source === 'admin' ? disabledChat : '') }
      )
      expect(result.current.some((group) => group.id === 'chat')).toBe(false)
    }
  )

  it.each([
    ['canvas', '/studio/canvas'],
    ['imageStudio', '/studio/image'],
    ['videoStudio', '/studio/video'],
  ])('单独关闭 %s 时保留聊天分组及其余入口', (module, url) => {
    const admin = JSON.stringify({ chat: { enabled: true, [module]: false } })
    const { result } = renderHook(
      () => useSidebarConfig(useSidebarData().navGroups),
      { wrapper: createWrapper(admin) }
    )
    const chatGroup = result.current.find((group) => group.id === 'chat')
    const studioLinks = chatGroup?.items.filter((item) =>
      item.url?.startsWith('/studio/')
    )
    expect(studioLinks).toHaveLength(2)
    expect(studioLinks?.some((item) => item.url === url)).toBe(false)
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
