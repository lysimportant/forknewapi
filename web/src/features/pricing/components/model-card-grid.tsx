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
import { useQueries } from '@tanstack/react-query'
import { ThumbsUp } from 'lucide-react'
import { memo, useMemo } from 'react'
import { useTranslation } from 'react-i18next'

import { getPerfMetricsSummary } from '@/features/performance-metrics/api'
import type { PerfSummaryAllData } from '@/features/performance-metrics/types'
import { requireServerSuccess } from '@/lib/server-error-message'
import { cn } from '@/lib/utils'

import { DEFAULT_PRICING_PAGE_SIZE, DEFAULT_TOKEN_UNIT } from '../constants'
import { useInfiniteModels } from '../hooks/use-infinite-models'
import { getVideoPluginSections } from '../lib/video-plugin-sections'
import type {
  PricingModel,
  TokenUnit,
  YuanliuAvailabilityMap,
  SeedanceAvailabilityMap,
} from '../types'
import { ModelCard } from './model-card'
import { ModelListFooter } from './model-list-footer'
import type { ModelPerfBadgeData } from './model-perf-badge'

const PERF_SUMMARY_HOURS = 24
const MAX_RECENT_MODELS = 50

function combinePerfBatches(
  results: { data: [string, ModelPerfBadgeData][] | undefined }[]
) {
  return results.map((result) => result.data)
}

export interface ModelCardGridProps {
  models: PricingModel[]
  onModelClick: (modelName: string) => void
  priceRate?: number
  usdExchangeRate?: number
  tokenUnit?: TokenUnit
  showRechargePrice?: boolean
  selectedGroup?: string
  groupByVideoPlugin?: boolean
  yuanliuAvailability?: YuanliuAvailabilityMap
  isYuanliuAvailabilityUnavailable?: boolean
  seedanceAvailability?: SeedanceAvailabilityMap
  isSeedanceAvailabilityUnavailable?: boolean
  isAdmin?: boolean
  togglingRecommendModel?: string
  onToggleRecommend?: (modelName: string, recommended: boolean) => void
  togglingMaintenanceModel?: string
  onToggleMaintenance?: (modelName: string, maintenance: boolean) => void
}

export const ModelCardGrid = memo(function ModelCardGrid(
  props: ModelCardGridProps
) {
  const { t } = useTranslation()
  const tokenUnit = props.tokenUnit ?? DEFAULT_TOKEN_UNIT
  const modelList = useInfiniteModels(props.models)
  const sections = useMemo(
    () =>
      props.groupByVideoPlugin
        ? getVideoPluginSections(modelList.visibleModels, props.selectedGroup)
        : null,
    [modelList.visibleModels, props.groupByVideoPlugin, props.selectedGroup]
  )

  const perfQueries = useMemo(() => {
    const batches: string[][] = []
    const seen = new Set<string>()
    const visibleModels = modelList.visibleModels
    for (
      let page = 0;
      page < visibleModels.length;
      page += DEFAULT_PRICING_PAGE_SIZE
    ) {
      const pageNames: string[] = []
      for (const model of visibleModels.slice(
        page,
        page + DEFAULT_PRICING_PAGE_SIZE
      )) {
        const name = model.model_name
        if (!name?.trim() || seen.has(name)) continue
        seen.add(name)
        pageNames.push(name)
      }
      for (
        let start = 0;
        start < pageNames.length;
        start += MAX_RECENT_MODELS
      ) {
        batches.push(pageNames.slice(start, start + MAX_RECENT_MODELS))
      }
    }

    return batches.map((names) => {
      const requested = new Set(names)
      return {
        queryKey: ['perf-metrics-summary', PERF_SUMMARY_HOURS, names],
        queryFn: async () =>
          requireServerSuccess(
            await getPerfMetricsSummary(PERF_SUMMARY_HOURS, names)
          ),
        staleTime: 60 * 1000,
        retry: false,
        select: (response: PerfSummaryAllData) => {
          const data = response.data
          const metricsWindow = {
            window_start: data?.window_start,
            window_end: data?.window_end,
          }
          const metrics = new Map<string, ModelPerfBadgeData>()
          // The endpoint can return summaries for models outside this batch.
          for (const model of data?.models ?? []) {
            if (requested.has(model.model_name)) {
              metrics.set(model.model_name, { ...model, ...metricsWindow })
            }
          }
          for (const [name, series] of Object.entries(
            data?.recent_success_series ?? {}
          )) {
            if (!requested.has(name)) continue
            metrics.set(name, {
              avg_latency_ms: Number.NaN,
              avg_tps: Number.NaN,
              success_rate: Number.NaN,
              ...metricsWindow,
              ...metrics.get(name),
              recent_success_series: series,
            })
          }
          return [...metrics]
        },
      }
    })
  }, [modelList.visibleModels])
  const perfBatches = useQueries({
    queries: perfQueries,
    combine: combinePerfBatches,
  })
  const perfMap = useMemo(
    () => new Map(perfBatches.flatMap((batch) => batch ?? [])),
    [perfBatches]
  )

  if (props.models.length === 0) {
    return null
  }

  const renderCards = (models: PricingModel[]) => (
    <div className='grid grid-cols-1 gap-2.5 min-[1400px]:grid-cols-5 sm:grid-cols-2 lg:grid-cols-3 xl:grid-cols-4'>
      {models.map((model) => (
        <ModelCard
          key={model.id ?? model.model_name}
          model={model}
          tokenUnit={tokenUnit}
          priceRate={props.priceRate}
          usdExchangeRate={props.usdExchangeRate}
          showRechargePrice={props.showRechargePrice}
          selectedGroup={props.selectedGroup}
          yuanliuAvailability={props.yuanliuAvailability}
          seedanceAvailability={props.seedanceAvailability}
          isSeedanceAvailabilityUnavailable={
            props.isSeedanceAvailabilityUnavailable
          }
          isYuanliuAvailabilityUnavailable={
            props.isYuanliuAvailabilityUnavailable
          }
          perf={perfMap.get(model.model_name || '')}
          isAdmin={props.isAdmin}
          isTogglingRecommend={
            props.togglingRecommendModel === model.model_name
          }
          onToggleRecommend={props.onToggleRecommend}
          isTogglingMaintenance={
            props.togglingMaintenanceModel === model.model_name
          }
          onToggleMaintenance={props.onToggleMaintenance}
          onClick={props.onModelClick}
        />
      ))}
    </div>
  )

  return (
    <div className='flex flex-col gap-4 sm:gap-5'>
      {sections
        ? sections.map(({ plugin, recommended, models }) => (
            <section
              key={recommended ? '__recommended__' : (plugin?.key ?? '')}
              className='space-y-3'
            >
              <h2
                className={cn(
                  'border-b pb-2 text-sm font-semibold',
                  recommended &&
                    'flex items-center gap-1.5 border-amber-400/50 text-amber-700 dark:text-amber-300'
                )}
                aria-label={
                  recommended ? t('Priority Recommended') : plugin?.name
                }
              >
                {recommended ? (
                  <>
                    <ThumbsUp aria-hidden className='size-3.5 fill-current' />
                    {t('Priority Recommended')}
                  </>
                ) : (
                  (plugin?.title ?? t('Other'))
                )}
              </h2>
              {renderCards(models)}
            </section>
          ))
        : renderCards(modelList.visibleModels)}

      <ModelListFooter
        count={modelList.visibleCount}
        total={props.models.length}
        hasMore={modelList.hasMore}
        onLoadMore={modelList.loadMore}
        sentinelRef={modelList.sentinelRef}
      />
    </div>
  )
})
