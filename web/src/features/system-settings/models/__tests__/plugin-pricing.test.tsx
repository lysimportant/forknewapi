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
import { act, render, screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { createRef } from 'react'
import { afterEach, expect, it, vi } from 'vitest'

import type {
  ModelPricingConfig,
  ModelPricingPluginVariant,
} from '@/features/model-pricing/api'
import { USD_PRICING_CURRENCY } from '@/features/model-pricing/currency'
import { ModelPricingPanel } from '@/features/model-pricing/model-pricing-panel'
import { pricingOptions } from '@/features/model-pricing/pricing'
import { supportsUnifiedVideoPricing } from '@/features/pricing/lib/task-expr'
import { api } from '@/lib/api'
import { useAuthStore } from '@/stores/auth-store'
import { usePricingPreferencesStore } from '@/stores/pricing-preferences-store'

import {
  ModelPricingEditorPanel,
  type ModelPricingEditorPanelHandle,
  type ModelRatioData,
} from '../model-pricing-sheet'
import { TaskPluginPricingEditor } from '../task-plugin-pricing-editor'

let client: QueryClient | undefined

afterEach(() => {
  client?.clear()
  useAuthStore.getState().auth.setUser(null)
  localStorage.clear()
  vi.restoreAllMocks()
})

it('keeps provider drafts across tabs and saves nested expressions with the model version', async () => {
  useAuthStore
    .getState()
    .auth.setUser({ id: 1, username: 'administrator', role: 100 })
  usePricingPreferencesStore.setState({ currency: 'USD' })
  const expression = 'tier("base", u("seconds") * 0.4)'
  const values = {
    'billing_setting.billing_mode': 'tiered_expr',
    'billing_setting.billing_expr': expression,
  }
  const snapshot: ModelPricingConfig = {
    entries: [
      {
        model_name: 'shared',
        version: 'version-with-providers',
        configured: values,
        effective: values,
        usage_schema: {
          seconds: {
            type: 'number',
            unit: 'second',
            description: 'Video unit price',
          },
        },
        plugin_variants: [
          {
            plugin_key: 'alpha',
            plugin_name: 'Alpha',
            usage_schema: {
              seconds: {
                type: 'number',
                unit: 'second',
                description: 'Video unit price',
              },
            },
            configured: '',
            effective: expression,
            compatible: true,
          },
          {
            plugin_key: 'beta',
            plugin_name: 'Beta',
            usage_schema: {
              credits: {
                type: 'number',
                unit: 'credit',
                description: 'Credit unit price',
              },
            },
            configured: '',
            effective: expression,
            compatible: false,
          },
        ],
      },
    ],
    options: pricingOptions({}),
    empty_version: 'empty',
  }
  vi.spyOn(api, 'get').mockImplementation(async (url) => {
    if (url === '/api/option/model_pricing') {
      return { data: { success: true, data: snapshot } }
    }
    if (url === '/api/pricing') {
      return { data: { success: true, data: [], vendors: [] } }
    }
    return { data: { success: true, data: {} } }
  })
  let finishSave: (() => void) | undefined
  const save = vi.spyOn(api, 'patch').mockImplementation(
    () =>
      new Promise((resolve) => {
        finishSave = () => resolve({ data: { success: true } })
      })
  )
  const dirty = vi.fn()
  client = new QueryClient({
    defaultOptions: { queries: { retry: false }, mutations: { retry: false } },
  })
  render(
    <QueryClientProvider client={client}>
      <ModelPricingPanel modelName='shared' onDirtyChange={dirty} />
    </QueryClientProvider>
  )
  const user = userEvent.setup()
  const defaultTab = await screen.findByRole('tab', { name: 'Default price' })
  expect(defaultTab).toHaveAttribute('aria-selected', 'true')
  expect(
    await screen.findByText(
      'The model-level expression cannot be evaluated by: Beta'
    )
  ).toBeVisible()
  await user.click(screen.getByRole('button', { name: 'Beta' }))
  const betaPanel = screen.getByRole('tabpanel', { name: 'Beta' })
  expect(
    within(betaPanel).getByText('Not configured for this provider')
  ).toBeVisible()
  const separate = within(betaPanel).getByRole('switch', {
    name: 'Set separately for this provider',
  })
  expect(separate).not.toBeChecked()
  await user.click(separate)
  expect(separate).toBeChecked()
  await user.click(separate)
  expect(separate).not.toBeChecked()
  expect(
    within(betaPanel).getByText('Use model-level expression')
  ).toBeVisible()
  expect(
    within(betaPanel).queryByRole('textbox', { name: 'credits' })
  ).not.toBeInTheDocument()
  await user.click(separate)
  const price = within(betaPanel).getByRole('textbox', { name: 'credits' })
  await user.clear(price)
  await user.type(price, '1.5')
  expect(dirty).toHaveBeenLastCalledWith(true)
  await user.click(defaultTab)
  expect(
    screen.queryByText(
      'The model-level expression cannot be evaluated by: Beta'
    )
  ).not.toBeInTheDocument()
  await user.click(screen.getByRole('tab', { name: 'Beta' }))
  expect(price).toHaveValue('1.5')
  await user.click(screen.getByRole('tab', { name: 'Ordinary price' }))
  await user.click(
    screen.getByRole('button', { name: 'Configure ordinary pricing' })
  )
  const ordinaryPrice = screen.getByRole('textbox', { name: 'Input price' })
  await user.clear(ordinaryPrice)
  await user.type(ordinaryPrice, '2')
  const saveButton = screen.getByRole('button', { name: 'Save model prices' })
  await user.click(saveButton)
  await waitFor(() => expect(save).toHaveBeenCalledOnce())
  expect(saveButton).toBeDisabled()
  const changes = save.mock.calls[0][1] as {
    changes: { expected_version: string; pricing: Record<string, unknown> }[]
  }
  expect(changes.changes[0].expected_version).toBe('version-with-providers')
  expect(changes.changes[0].pricing['billing_setting.billing_expr']).toBe(
    'tier("base", p * 2 + c * 0)'
  )
  expect(
    changes.changes[0].pricing['billing_setting.plugin_billing_expr']
  ).toEqual({ alpha: expression, beta: 'tier("base", u("credits") * 1.5)' })
  await act(async () => {
    finishSave?.()
  })
  await waitFor(() => expect(saveButton).toBeEnabled())
})

it.each([
  { kind: 'unconfigured', expression: '' },
  {
    kind: 'previously configured',
    expression: 'tier( "legacy", u("count") * 0.25 )',
  },
])(
  'shows and saves $kind channel-routed Seedance pricing without provider variants',
  async ({ expression }) => {
    useAuthStore
      .getState()
      .auth.setUser({ id: 1, username: 'administrator', role: 100 })
    usePricingPreferencesStore.setState({ currency: 'USD' })
    const values = expression
      ? {
          'billing_setting.billing_mode': 'tiered_expr',
          'billing_setting.billing_expr': expression,
        }
      : {}
    const snapshot: ModelPricingConfig = {
      entries: [
        {
          model_name: 'LLseadanco2.5',
          version: 'channel-routed-model',
          configured: values,
          effective: values,
          task_plugin_key: 'seedance-video',
          usage_schema: {
            count: { type: 'number', unit: 'count' },
            seconds: { type: 'number', unit: 'second' },
            video_resolution: { enum: ['480p', '720p', '1080p', '2k'] },
          },
        },
      ],
      options: pricingOptions({}),
      empty_version: 'empty',
    }
    vi.spyOn(api, 'get').mockImplementation(async (url) => {
      if (url === '/api/option/model_pricing') {
        return { data: { success: true, data: snapshot } }
      }
      return { data: { success: true, data: [], vendors: [] } }
    })
    const save = vi.spyOn(api, 'patch').mockResolvedValue({
      data: { success: true },
    })
    client = new QueryClient({
      defaultOptions: {
        queries: { retry: false },
        mutations: { retry: false },
      },
    })
    render(
      <QueryClientProvider client={client}>
        <ModelPricingPanel modelName='LLseadanco2.5' />
      </QueryClientProvider>
    )

    const rowInput480 = await screen.findByRole('textbox', {
      name: 'Unit price: count: video_resolution: 480p',
    })
    expect(rowInput480).toBeVisible()
    const user = userEvent.setup()
    for (const resolution of ['480p', '720p', '1080p', '2k']) {
      expect(
        screen.getByRole('textbox', {
          name: `Unit price: count: video_resolution: ${resolution}`,
        })
      ).toBeVisible()
    }
    await user.click(screen.getByRole('button', { name: 'Save model prices' }))
    await waitFor(() =>
      expect(save).toHaveBeenCalledWith('/api/option/model_pricing', {
        changes: [
          expect.objectContaining({
            model_name: 'LLseadanco2.5',
            expected_version: 'channel-routed-model',
            pricing: expect.objectContaining({
              'billing_setting.billing_mode': 'tiered_expr',
              'billing_setting.billing_expr':
                expression || 'tier("base", u("count") * 0)',
            }),
          }),
        ],
      })
    )
  }
)

it.each(['another-video', 'seedance-video-preview', undefined])(
  'keeps generic task pricing and its saved expression for plugin key %s',
  async (pluginKey) => {
    useAuthStore
      .getState()
      .auth.setUser({ id: 1, username: 'administrator', role: 100 })
    usePricingPreferencesStore.setState({ currency: 'USD' })
    const expression =
      'tier( "legacy", u("count") * 0.25 + u("seconds") * 0.04 )'
    const values = {
      'billing_setting.billing_mode': 'tiered_expr',
      'billing_setting.billing_expr': expression,
    }
    const snapshot: ModelPricingConfig = {
      entries: [
        {
          model_name: 'seedance-looking-model-name',
          version: 'generic-model',
          configured: values,
          effective: values,
          task_plugin_key: pluginKey,
          usage_schema: seedanceVariant().usage_schema,
        },
      ],
      options: pricingOptions({}),
      empty_version: 'empty',
    }
    vi.spyOn(api, 'get').mockImplementation(async (url) => {
      if (url === '/api/option/model_pricing') {
        return { data: { success: true, data: snapshot } }
      }
      return { data: { success: true, data: [], vendors: [] } }
    })
    const save = vi.spyOn(api, 'patch').mockResolvedValue({
      data: { success: true },
    })
    client = new QueryClient({
      defaultOptions: {
        queries: { retry: false },
        mutations: { retry: false },
      },
    })
    render(
      <QueryClientProvider client={client}>
        <ModelPricingPanel modelName='seedance-looking-model-name' />
      </QueryClientProvider>
    )

    expect(
      await screen.findByRole('combobox', { name: 'Editor mode' })
    ).toBeVisible()
    expect(
      screen.queryByRole('tab', { name: 'Seconds × resolution' })
    ).not.toBeInTheDocument()
    await userEvent
      .setup()
      .click(screen.getByRole('button', { name: 'Save model prices' }))
    await waitFor(() =>
      expect(save).toHaveBeenCalledWith('/api/option/model_pricing', {
        changes: [
          expect.objectContaining({
            model_name: 'seedance-looking-model-name',
            expected_version: 'generic-model',
            pricing: expect.objectContaining(values),
          }),
        ],
      })
    )
  }
)

it('keeps long provider names accessible while allowing the tabs to wrap', () => {
  const longName =
    'Provider with a long international service name and a regional deployment designation'
  render(
    <TaskPluginPricingEditor
      variants={[
        {
          plugin_key: 'alpha',
          plugin_name: 'Alpha',
          usage_schema: {},
          configured: '',
          effective: '1',
          compatible: true,
        },
        {
          plugin_key: 'beta',
          plugin_name: longName,
          usage_schema: {},
          configured: '',
          effective: '1',
          compatible: true,
        },
      ]}
      expressions={{}}
      onChange={vi.fn()}
      modelExpression='1'
      currency={USD_PRICING_CURRENCY}
    >
      <span>Default editor</span>
    </TaskPluginPricingEditor>
  )
  expect(screen.getByRole('tablist', { name: 'Provider' })).toHaveClass(
    'flex-wrap'
  )
  expect(screen.getByRole('tab', { name: longName })).toHaveClass(
    'max-w-full',
    'min-w-0'
  )
  expect(screen.getByText(longName)).toHaveAttribute('title', longName)
})

it('lets an administrator remove an unavailable provider’s saved price', async () => {
  const expression = 'u("images")'
  const { ref } = renderEditor(
    {
      name: 'shared',
      billingMode: 'tiered_expr',
      billingExpr: expression,
      pluginBillingExpr: { retired: expression },
    },
    [
      {
        plugin_key: 'retired',
        plugin_name: 'Retired',
        stale: true,
        usage_schema: {},
        configured: expression,
        effective: '',
        compatible: false,
      },
    ]
  )
  const user = userEvent.setup()
  await user.click(screen.getByRole('tab', { name: 'Retired' }))
  expect(
    screen.getByText('This provider is unavailable for this model.')
  ).toBeVisible()
  await user.click(screen.getByRole('button', { name: 'Remove saved price' }))
  expect(await ref.current?.commitDraft()).toMatchObject({
    pluginBillingExpr: {},
    billingExpr: expression,
  })
  expect(screen.getByRole('tab', { name: 'Default price' })).toHaveAttribute(
    'aria-selected',
    'true'
  )
})

it('shows pending server validation for an expression the browser cannot check', async () => {
  render(
    <TaskPluginPricingEditor
      variants={[
        {
          plugin_key: 'alpha',
          plugin_name: 'Alpha',
          usage_schema: {},
          configured: '',
          effective: '1',
          compatible: true,
        },
      ]}
      expressions={{}}
      onChange={vi.fn()}
      modelExpression='futureFunction()'
      currency={USD_PRICING_CURRENCY}
    >
      <span>Default editor</span>
    </TaskPluginPricingEditor>
  )
  await userEvent.setup().click(screen.getByRole('tab', { name: 'Alpha' }))
  expect(
    screen.getByText('Expression compatibility will be checked when saving.')
  ).toBeVisible()
})

function renderEditor(
  editData: ModelRatioData,
  variants: ModelPricingPluginVariant[],
  dirty = vi.fn(),
  taskPluginKey?: string
) {
  usePricingPreferencesStore.setState({ currency: 'USD' })
  vi.spyOn(api, 'get').mockResolvedValue({
    data: { success: true, data: [], vendors: [] },
  })
  vi.spyOn(api, 'post').mockResolvedValue({
    data: { success: true, data: { effective: {} } },
  })
  client = new QueryClient({ defaultOptions: { queries: { retry: false } } })
  const ref = createRef<ModelPricingEditorPanelHandle>()
  render(
    <QueryClientProvider client={client}>
      <ModelPricingEditorPanel
        ref={ref}
        embedded
        editData={editData}
        pluginVariants={variants}
        taskPluginKey={taskPluginKey}
        onDirtyChange={dirty}
      />
    </QueryClientProvider>
  )
  return { ref, dirty }
}

it('shows and removes a single provider override while retaining the per-call default', async () => {
  const expression = 'tier("base", u("seconds") * 0.4)'
  const { ref } = renderEditor(
    {
      name: 'shared',
      billingMode: 'per-request',
      price: '0.25',
      pluginBillingExpr: { alpha: expression },
    },
    [
      {
        plugin_key: 'alpha',
        plugin_name: 'Alpha',
        usage_schema: { seconds: { type: 'number', unit: 'second' } },
        configured: expression,
        effective: expression,
        compatible: true,
      },
    ]
  )
  expect(
    screen.getByRole('tab', { name: 'Per-request (deprecated)' })
  ).toHaveAttribute('aria-selected', 'true')
  const user = userEvent.setup()
  await user.click(screen.getByRole('tab', { name: 'Alpha' }))
  await user.click(
    screen.getByRole('switch', { name: 'Set separately for this provider' })
  )
  expect(screen.getByText('Use model-level pricing')).toBeVisible()
  expect(await ref.current?.commitDraft()).toMatchObject({
    billingMode: 'per-request',
    price: '0.25',
    pluginBillingExpr: {},
  })
})

it('clears dirty state after restoring an override in a different key order', async () => {
  const expression = 'tier("base", u("seconds") * 0.4)'
  const { dirty } = renderEditor(
    {
      name: 'shared',
      billingMode: 'tiered_expr',
      billingExpr: expression,
      pluginBillingExpr: { alpha: expression, beta: expression },
    },
    ['alpha', 'beta'].map((key) => ({
      plugin_key: key,
      plugin_name: key,
      usage_schema: { seconds: { type: 'number', unit: 'second' } },
      configured: expression,
      effective: expression,
      compatible: true,
    }))
  )
  const user = userEvent.setup()
  await user.click(screen.getByRole('tab', { name: 'alpha' }))
  const toggle = screen.getByRole('switch', {
    name: 'Set separately for this provider',
  })
  await user.click(toggle)
  expect(dirty).toHaveBeenLastCalledWith(true)
  await user.click(toggle)
  expect(dirty).toHaveBeenLastCalledWith(false)
})

it('opens task expression pricing when only provider metadata supplies a schema', async () => {
  renderEditor(
    { name: 'shared', billingMode: 'per-token' },
    ['alpha', 'beta'].map((key) => ({
      plugin_key: key,
      plugin_name: key,
      usage_schema: { seconds: { type: 'number', unit: 'second' } },
      configured: '',
      effective: '',
      compatible: false,
    }))
  )
  await waitFor(() =>
    expect(screen.getByRole('tab', { name: 'Expression' })).toHaveAttribute(
      'aria-selected',
      'true'
    )
  )
  expect(screen.getByRole('textbox', { name: 'seconds' })).toBeVisible()
})

/** Seedance 渠道的统一七字段定价元数据，模型名称可以是渠道配置的任意精确 ID。 */
function seedanceVariant(configured = ''): ModelPricingPluginVariant {
  return {
    plugin_key: 'seedance-video',
    plugin_name: 'Seedance Video',
    usage_schema: {
      count: { type: 'number', unit: 'count' },
      seconds: { type: 'number', unit: 'second' },
      input_images: { type: 'number', unit: 'count' },
      input_videos: { type: 'number', unit: 'count' },
      input_video_seconds: { type: 'number', unit: 'second' },
      input_audios: { type: 'number', unit: 'count' },
      resolution: {
        enum: ['480P', '720P', '768P', '1080P', '2K', '4K'],
      },
    },
    configured,
    effective: configured,
    compatible: true,
  }
}

/** NSKeven/V6K 等插件视频渠道的统一七字段定价元数据。 */
function unifiedVideoVariant(
  pluginKey: string,
  pluginName: string,
  configured = ''
): ModelPricingPluginVariant {
  return {
    plugin_key: pluginKey,
    plugin_name: pluginName,
    usage_schema: {
      count: { type: 'number', unit: 'count' },
      seconds: { type: 'number', unit: 'second' },
      input_images: { type: 'number', unit: 'count' },
      input_videos: { type: 'number', unit: 'count' },
      input_video_seconds: { type: 'number', unit: 'second' },
      input_audios: { type: 'number', unit: 'count' },
      resolution: {
        enum: ['480P', '720P', '768P', '1080P', '2K', '4K'],
      },
    },
    configured,
    effective: configured,
    compatible: true,
  }
}

/** MegaAi 渠道的统一七字段定价元数据。 */
function megaAiVariant(configured = ''): ModelPricingPluginVariant {
  return unifiedVideoVariant('megaviews-video', 'MegaAi 视频', configured)
}

/** MegaAi 支持输入素材计费后的完整用量 schema。 */
function megaAiMediaVariant(configured = ''): ModelPricingPluginVariant {
  return {
    plugin_key: 'megaviews-video',
    plugin_name: 'MegaAi 视频',
    usage_schema: {
      count: {
        type: 'number',
        unit: 'count',
        description: { en: 'Video generation unit price' },
      },
      seconds: {
        type: 'number',
        unit: 'second',
        description: { en: 'Video generation unit price' },
      },
      input_images: {
        type: 'number',
        unit: 'count',
        description: { en: 'Input image unit price' },
      },
      input_videos: {
        type: 'number',
        unit: 'count',
        description: { en: 'Input video unit price' },
      },
      input_audios: {
        type: 'number',
        unit: 'count',
        description: { en: 'Input audio unit price' },
      },
      input_video_seconds: {
        type: 'number',
        unit: 'second',
        description: { en: 'Input video unit price' },
      },
      video_resolution: {
        enum: ['480p', '720p', '768p', '1080p', '4k'],
      },
    },
    configured,
    effective: configured,
    compatible: true,
  }
}

it('edits unified resolution and additive prices while preserving request rules', async () => {
  const original = 'tier( "original", u("count") * 0.25 )'
  const rules = 'header("x-priority") == "high" ? 2 : 1'
  const { ref, dirty } = renderEditor(
    {
      name: 'arbitrary-channel-video-id',
      billingMode: 'tiered_expr',
      billingExpr: original,
      requestRuleExpr: rules,
    },
    [seedanceVariant()]
  )
  const save = vi.spyOn(api, 'patch')
  const user = userEvent.setup()
  await waitFor(() =>
    expect(
      screen.getByRole('textbox', {
        name: 'Unit price: seconds: resolution: 480P',
      })
    ).toBeVisible()
  )
  expect(dirty).toHaveBeenLastCalledWith(false)
  expect(await ref.current?.commitDraft()).toMatchObject({
    billingExpr: original,
    requestRuleExpr: rules,
  })

  const hdSeconds = screen.getByRole('textbox', {
    name: 'Unit price: seconds: resolution: 1080P',
  })
  await user.clear(hdSeconds)
  await user.type(hdSeconds, '0.08')
  const draft = await ref.current?.commitDraft()
  expect(draft?.billingExpr).toContain(
    'u("resolution") == "1080P" ? tier("1080P", u("count") * 0.25 + u("seconds") * 0.08)'
  )
  expect(draft?.requestRuleExpr).toBe(rules)
  expect(save).not.toHaveBeenCalled()
})

it.each([
  {
    key: 'seedance-video',
    variant: seedanceVariant(),
  },
  {
    key: 'megaviews-video',
    variant: megaAiVariant(),
  },
])(
  'starts an unconfigured sole $key provider with default zero-count expression',
  async ({ variant }) => {
    const { ref } = renderEditor(
      { name: 'channel-configured-model', billingMode: 'tiered_expr' },
      [variant]
    )
    await waitFor(() =>
      expect(
        screen.getByRole('textbox', {
          name: 'Unit price: seconds: resolution: 480P',
        })
      ).toBeVisible()
    )
    expect((await ref.current?.commitDraft())?.billingExpr).toBe(
      'tier("base", u("count") * 0)'
    )
  }
)

it('uses TaskUsagePricingEditor per provider key on a shared model', async () => {
  const generic = 'tier("base", u("seconds") * 0.4)'
  const { ref } = renderEditor(
    {
      name: 'seedance-looking-model-name',
      billingMode: 'tiered_expr',
      billingExpr: generic,
      pluginBillingExpr: { 'seedance-video': 'tier("base", u("count") * 0.3)' },
    },
    [
      {
        plugin_key: 'another-video',
        plugin_name: 'Another Video',
        usage_schema: { seconds: { type: 'number', unit: 'second' } },
        configured: '',
        effective: generic,
        compatible: true,
      },
      seedanceVariant('tier("base", u("count") * 0.3)'),
    ]
  )
  const user = userEvent.setup()
  await user.click(screen.getByRole('tab', { name: 'Seedance Video' }))
  const input = screen.getByRole('textbox', {
    name: 'Unit price: seconds: resolution: 2K',
  })
  await user.clear(input)
  await user.type(input, '0.12')
  await user.click(screen.getByRole('tab', { name: 'Default price' }))
  await user.click(screen.getByRole('tab', { name: 'Seedance Video' }))
  expect(input).toHaveValue('0.12')
  const draft = await ref.current?.commitDraft()
  expect(draft?.billingExpr).toBe(generic)
  expect(draft?.pluginBillingExpr?.['seedance-video']).toContain(
    'u("resolution") == "2K" ? tier("2K", u("count") * 0.3 + u("seconds") * 0.12)'
  )
})

it.each([
  {
    key: 'nskeven-video',
    variant: unifiedVideoVariant('nskeven-video', 'NSKeven 视频'),
    tab: '1080P',
    price: '0.06',
  },
  {
    key: 'megaviews-video',
    variant: megaAiVariant(),
    tab: '768P',
    price: '0.05',
  },
])(
  'derives all six resolution matrix rows for $key from the unified usage schema',
  async ({ key, variant, tab, price }) => {
    const { ref } = renderEditor(
      { name: `${key}-any-video-model`, billingMode: 'tiered_expr' },
      [variant]
    )
    const user = userEvent.setup()
    await waitFor(() =>
      expect(
        screen.getByRole('textbox', {
          name: 'Unit price: seconds: resolution: 480P',
        })
      ).toBeVisible()
    )
    for (const tier of ['480P', '720P', '768P', '1080P', '2K', '4K']) {
      expect(
        screen.getByRole('textbox', {
          name: `Unit price: seconds: resolution: ${tier}`,
        })
      ).toBeVisible()
    }
    const input = screen.getByRole('textbox', {
      name: `Unit price: seconds: resolution: ${tab}`,
    })
    await user.clear(input)
    await user.type(input, price)
    const draft = await ref.current?.commitDraft()
    expect(draft?.billingExpr).toContain(
      `tier(${JSON.stringify(tab)}, u("seconds") * ${price})`
    )
  }
)

it.each([
  {
    key: 'v6k-video',
    name: 'V6K 视频',
    variant: unifiedVideoVariant('v6k-video', 'V6K 视频'),
  },
  { key: 'megaviews-video', name: 'MegaAi 视频', variant: megaAiVariant() },
])(
  'offers unified TaskUsagePricingEditor tabs on a $key provider override',
  async ({ key, name, variant }) => {
    const generic = 'tier("base", u("seconds") * 0.4)'
    const { ref } = renderEditor(
      {
        name: `shared-${key}-model`,
        billingMode: 'tiered_expr',
        billingExpr: generic,
      },
      [
        variant,
        {
          plugin_key: 'another-video',
          plugin_name: 'Another Video',
          usage_schema: {
            seconds: { type: 'number', unit: 'second' },
          },
          configured: '',
          effective: generic,
          compatible: true,
        },
      ]
    )
    const user = userEvent.setup()
    await waitFor(() => expect(screen.getByRole('tab', { name })).toBeVisible())
    await user.click(screen.getByRole('tab', { name }))
    await user.click(
      screen.getByRole('switch', { name: 'Set separately for this provider' })
    )
    const price = screen.getByRole('textbox', {
      name: 'Unit price: seconds: resolution: 720P',
    })
    await user.clear(price)
    await user.type(price, '0.05')
    const draft = await ref.current?.commitDraft()
    expect(draft?.pluginBillingExpr?.[key]).toContain(
      'u("resolution") == "720P" ? tier("720P", u("seconds") * 0.05)'
    )
    expect(draft?.pluginBillingExpr?.[key]).not.toContain('u("count") * 0 +')
  }
)

it('keeps the unified video editor only for schemas limited to call and seconds prices', () => {
  expect(
    supportsUnifiedVideoPricing({
      count: { type: 'number', unit: 'count' },
      seconds: { type: 'number', unit: 'second' },
      video_resolution: { enum: ['480p', '720p'] },
    })
  ).toBe(true)
  expect(
    supportsUnifiedVideoPricing({
      count: { type: 'number', unit: 'count' },
      seconds: { type: 'number', unit: 'second' },
      input_images: { type: 'number', unit: 'count' },
    })
  ).toBe(false)
})

it('shows reference media prices for a unified video schema that declares them', async () => {
  renderEditor({ name: 'kling-4.0', billingMode: 'tiered_expr' }, [
    megaAiMediaVariant(),
  ])
  expect(
    await screen.findByRole('columnheader', {
      name: /Input image unit price/,
    })
  ).toBeVisible()
  expect(
    screen.getByRole('columnheader', { name: /Input audio unit price/ })
  ).toBeVisible()
  expect(screen.queryByRole('tab', { name: 'Seconds × resolution' })).toBeNull()
})

it('configures matrix prices, free allowance, usage surcharge, and request rule preset together', async () => {
  const { ref } = renderEditor({ name: 'kling-4.0', billingMode: 'tiered_expr' }, [
    megaAiMediaVariant(),
  ])
  const user = userEvent.setup()
  const img480 = await screen.findByRole('textbox', {
    name: 'Input image unit price: video_resolution: 480p',
  })
  await user.clear(img480)
  await user.type(img480, '0.02')

  const freeImg = screen.getByRole('spinbutton', {
    name: 'Free allowance: input_images',
  })
  await user.clear(freeImg)
  await user.type(freeImg, '5')
  expect(screen.getByText('First 5 unit free')).toBeVisible()

  await user.click(screen.getByRole('switch', { name: 'Usage surcharge' }))
  const threshold = screen.getByRole('spinbutton', { name: 'Threshold' })
  await user.clear(threshold)
  await user.type(threshold, '15')

  await user.click(screen.getByRole('button', { name: 'Priority channel ×2' }))

  const draft = await ref.current?.commitDraft()
  expect(draft?.billingExpr).toContain('max(u("input_images") - 5, 0) * 0.02')
  expect(draft?.billingExpr).toContain('> 15 ? 2 : 1')
  expect(draft?.requestRuleExpr).toBe('(param("fast_mode") == true ? 2 : 1)')
})

it('configures ordinary pricing while preserving unified video prices and request rules', async () => {
  const expression = 'tier("base", u("count") * 0.3)'
  const rules = '(header("x-priority") == "high" ? 2 : 1)'
  const { ref } = renderEditor(
    {
      name: 'custom-channel-model',
      billingMode: 'tiered_expr',
      billingExpr: expression,
      requestRuleExpr: rules,
    },
    [seedanceVariant()]
  )
  const user = userEvent.setup()
  await user.click(screen.getByRole('tab', { name: 'Ordinary price' }))
  await user.click(
    screen.getByRole('button', { name: 'Configure ordinary pricing' })
  )
  const price = screen.getByRole('textbox', { name: 'Input price' })
  await user.clear(price)
  await user.type(price, '2.5')
  await user.click(screen.getByRole('tab', { name: 'Seedance Video' }))
  expect(
    screen.getByRole('textbox', {
      name: 'Unit price: count: resolution: 480P',
    })
  ).toHaveValue('0.3')
  expect(await ref.current?.commitDraft()).toMatchObject({
    billingExpr: 'tier("base", p * 2.5 + c * 0)',
    requestRuleExpr: '',
    pluginBillingExpr: {
      'seedance-video':
        '(tier("base", u("count") * 0.3)) * (header("x-priority") == "high" ? 2 : 1)',
    },
  })
})

it('configures ordinary OpenAI pricing while preserving inherited and saved plugin prices', async () => {
  const expression = 'tier("base", u("seconds") * 0.4)'
  const savedOverride = 'tier("base", u("seconds") * 0.7)'
  const { ref, dirty } = renderEditor(
    {
      name: 'shared',
      billingMode: 'tiered_expr',
      billingExpr: expression,
      pluginBillingExpr: { beta: savedOverride },
    },
    ['alpha', 'beta'].map((key) => ({
      plugin_key: key,
      plugin_name: key,
      usage_schema: { seconds: { type: 'number', unit: 'second' } },
      configured: key === 'beta' ? savedOverride : '',
      effective: key === 'beta' ? savedOverride : expression,
      compatible: true,
    }))
  )
  const user = userEvent.setup()
  await user.click(screen.getByRole('tab', { name: 'Ordinary price' }))
  expect(dirty).toHaveBeenLastCalledWith(false)
  expect(await ref.current?.commitDraft()).toMatchObject({
    billingExpr: expression,
    pluginBillingExpr: { beta: savedOverride },
  })
  await user.click(
    screen.getByRole('button', { name: 'Configure ordinary pricing' })
  )
  const price = screen.getByRole('textbox', { name: 'Input price' })
  await user.clear(price)
  await user.type(price, '2.5')
  expect(dirty).toHaveBeenLastCalledWith(true)
  await user.click(screen.getByRole('tab', { name: 'alpha' }))
  expect(screen.getByRole('textbox', { name: 'seconds' })).toHaveValue('0.4')
  await user.click(screen.getByRole('tab', { name: 'beta' }))
  expect(screen.getByRole('textbox', { name: 'seconds' })).toHaveValue('0.7')
  const draft = await ref.current?.commitDraft()
  expect(draft).toMatchObject({
    billingMode: 'tiered_expr',
    billingExpr: 'tier("base", p * 2.5 + c * 0)',
    pluginBillingExpr: { alpha: expression, beta: savedOverride },
  })
})

it('starts ordinary image pricing per returned image and keeps the plugin image price', async () => {
  const expression = 'tier("base", u("image_count") * 0.04)'
  const { ref } = renderEditor(
    {
      name: 'image-model',
      billingMode: 'tiered_expr',
      billingExpr: expression,
    },
    [
      {
        plugin_key: 'alibaba',
        plugin_name: 'Alibaba',
        usage_schema: { image_count: { type: 'number', unit: 'count' } },
        configured: '',
        effective: expression,
        compatible: true,
      },
    ]
  )
  const user = userEvent.setup()
  await user.click(screen.getByRole('tab', { name: 'Ordinary price' }))
  await user.click(
    screen.getByRole('button', { name: 'Configure ordinary pricing' })
  )
  const price = screen.getByRole('textbox', { name: 'Price per image' })
  await user.clear(price)
  await user.type(price, '0.02')
  expect(
    within(screen.getByRole('tabpanel', { name: 'Default price' })).getByRole(
      'tablist'
    )
  ).toHaveClass('flex-wrap')
  const ordinary = screen.getByRole('tab', { name: 'Default price' })
  await user.click(ordinary)
  await user.keyboard('{ArrowRight}{Enter}')
  expect(screen.getByRole('tab', { name: 'Alibaba' })).toHaveAttribute(
    'aria-selected',
    'true'
  )
  await user.keyboard('{ArrowLeft}{Enter}')
  expect(ordinary).toHaveAttribute('aria-selected', 'true')
  expect(price).toHaveValue('0.02')
  expect(await ref.current?.commitDraft()).toMatchObject({
    billingExpr: 'tier("image", fixed(0.02)) * image_count',
    pluginBillingExpr: { alibaba: expression },
  })
})

it.each([
  ['token', 'tier("base", p * 2 + c * 4)', 'Input price', '2'],
  [
    'per-image',
    'tier("image", fixed(0.04)) * image_count',
    'Price per image',
    '0.04',
  ],
  ['explicit zero', 'tier("free", fixed(0))', 'Price per request', '0'],
])(
  'loads ordinary %s pricing independently of plugin usage metadata',
  async (_kind, expression, field, value) => {
    const override = 'tier("base", u("seconds") * 0.4)'
    const { ref } = renderEditor(
      {
        name: 'shared',
        billingMode: 'tiered_expr',
        billingExpr: expression,
        pluginBillingExpr: { alpha: override },
      },
      [
        {
          plugin_key: 'alpha',
          plugin_name: 'Alpha',
          usage_schema: { seconds: { type: 'number', unit: 'second' } },
          configured: override,
          effective: override,
          compatible: true,
        },
      ]
    )
    expect(screen.getByRole('tab', { name: 'Default price' })).toHaveAttribute(
      'aria-selected',
      'true'
    )
    expect(
      screen.getByRole('complementary', { name: 'Preview' })
    ).toHaveTextContent('Default price · Preview')
    expect(screen.getByRole('textbox', { name: field })).toHaveValue(value)
    const user = userEvent.setup()
    await user.click(screen.getByRole('tab', { name: 'Alpha' }))
    const price = screen.getByRole('textbox', { name: 'seconds' })
    expect(
      screen.getByRole('switch', { name: 'Set separately for this provider' })
    ).toHaveAttribute('aria-disabled', 'true')
    await user.clear(price)
    await user.type(price, '0.6')
    expect(await ref.current?.commitDraft()).toMatchObject({
      billingExpr: expression,
      pluginBillingExpr: { alpha: 'tier("base", u("seconds") * 0.6)' },
    })
  }
)

it.each([
  {
    pricing: 'a token ratio',
    editData: { name: 'chat-task', billingMode: 'per-token', ratio: '10' },
    configured: false,
  },
  {
    pricing: 'a per-call price',
    editData: { name: 'chat-task', billingMode: 'per-request', price: '0.04' },
    configured: true,
  },
] satisfies {
  pricing: string
  editData: ModelRatioData
  configured: boolean
}[])(
  'shows whether a plugin that also relays the model inherits $pricing',
  async (testCase) => {
    renderEditor(testCase.editData, [
      {
        plugin_key: 'alpha',
        plugin_name: 'Alpha',
        usage_schema: { seconds: { type: 'number', unit: 'second' } },
        configured: '',
        effective: '',
        compatible: false,
        relay: true,
      },
    ])
    await userEvent.setup().click(screen.getByRole('tab', { name: 'Alpha' }))
    const panel = screen.getByRole('tabpanel', { name: 'Alpha' })
    expect(
      within(panel).queryByText('Not configured for this provider') !== null
    ).toBe(!testCase.configured)
    expect(within(panel).queryByText('Use model-level pricing') !== null).toBe(
      testCase.configured
    )
  }
)

it.each([
  {
    expression: 'tier("base", p * 2 + c * 8)',
    relay: false,
    configured: false,
  },
  {
    expression: 'tier("images", image_count * 0.04)',
    relay: false,
    configured: false,
  },
  { expression: 'tier("flat", 0.04)', relay: true, configured: false },
  {
    expression: 'tier("base", u("seconds") * 0.4)',
    relay: true,
    configured: true,
  },
  { expression: 'tier("flat", 0.04)', relay: false, configured: true },
])(
  'marks the inherited expression $expression for a plugin with relay $relay as configured: $configured',
  async (testCase) => {
    render(
      <TaskPluginPricingEditor
        variants={[
          {
            plugin_key: 'alpha',
            plugin_name: 'Alpha',
            usage_schema: { seconds: { type: 'number', unit: 'second' } },
            configured: '',
            effective: testCase.expression,
            compatible: testCase.configured,
            relay: testCase.relay,
          },
        ]}
        expressions={{}}
        onChange={vi.fn()}
        modelExpression={testCase.expression}
        modelBillingMode='tiered_expr'
        currency={USD_PRICING_CURRENCY}
      >
        <span>Default editor</span>
      </TaskPluginPricingEditor>
    )
    expect(
      screen.queryByText(
        'The model-level expression cannot be evaluated by: Alpha'
      ) !== null
    ).toBe(!testCase.configured)
    await userEvent.setup().click(screen.getByRole('tab', { name: 'Alpha' }))
    expect(
      screen.queryByText('Not configured for this provider') !== null
    ).toBe(!testCase.configured)
  }
)
