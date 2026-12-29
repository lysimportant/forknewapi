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
import { ChevronRight, ThumbsUp, Wrench } from 'lucide-react'
import { memo, useMemo, type ReactNode } from 'react'
import { useTranslation } from 'react-i18next'

import { CopyButton } from '@/components/copy-button'
import { Button } from '@/components/ui/button'
import { Card, CardContent, CardFooter, CardHeader } from '@/components/ui/card'
import {
  Tooltip,
  TooltipContent,
  TooltipTrigger,
} from '@/components/ui/tooltip'
import { getLobeIcon } from '@/lib/lobe-icon'
import { cn } from '@/lib/utils'
import { useSystemConfigStore } from '@/stores/system-config-store'

import { DEFAULT_TOKEN_UNIT } from '../constants'
import { useBillingTime } from '../hooks/use-billing-time'
import {
  getDynamicDisplayGroupRatio,
  getDynamicPriceUnitLabelKey,
  getDynamicPricingSummary,
  isUnconfiguredTaskUsageModel,
} from '../lib/dynamic-price'
import { parseTags } from '../lib/filters'
import { isTokenBasedModel } from '../lib/model-helpers'
import { withBasePricing } from '../lib/plugin-pricing'
import { formatPrice, formatRequestPrice } from '../lib/price'
import { taskPriceLabel, taskUsageUnitLabel } from '../lib/task-price-display'
import type {
  PricingModel,
  PriceType,
  TokenUnit,
  YuanliuAvailabilityMap,
  SeedanceAvailabilityMap,
} from '../types'
import { ModelBillingModeBadge } from './model-billing-mode-badge'
import { ModelPerfBadge, type ModelPerfBadgeData } from './model-perf-badge'
import { TaskSurchargeNote } from './task-surcharge-note'
import {
  YuanliuAvailabilityBadge,
  SeedanceAvailabilityBadge,
} from './yuanliu-availability-badge'

export interface ModelCardProps {
  model: PricingModel
  onClick: (modelName: string) => void
  priceRate?: number
  usdExchangeRate?: number
  tokenUnit?: TokenUnit
  showRechargePrice?: boolean
  selectedGroup?: string
  perf?: ModelPerfBadgeData
  yuanliuAvailability?: YuanliuAvailabilityMap
  isYuanliuAvailabilityUnavailable?: boolean
  seedanceAvailability?: SeedanceAvailabilityMap
  isSeedanceAvailabilityUnavailable?: boolean
  isAdmin?: boolean
  isTogglingRecommend?: boolean
  onToggleRecommend?: (modelName: string, recommended: boolean) => void
  isTogglingMaintenance?: boolean
  onToggleMaintenance?: (modelName: string, maintenance: boolean) => void
}

export const ModelCard = memo(function ModelCard(props: ModelCardProps) {
  const { t, i18n } = useTranslation()
  const tokenUnit = props.tokenUnit ?? DEFAULT_TOKEN_UNIT
  const priceRate = props.priceRate ?? 1
  const usdExchangeRate = props.usdExchangeRate ?? 1
  const showRechargePrice = props.showRechargePrice ?? false
  // Prices summarise the model-level price when ordinary requests pay it.
  const model = useMemo(() => withBasePricing(props.model), [props.model])
  const isTokenBased = isTokenBasedModel(model)
  const tokenUnitLabel = tokenUnit === 'K' ? '1K' : '1M'
  const tags = parseTags(props.model.tags)
  const groups = props.model.enable_groups || []
  const endpoints = props.model.supported_endpoint_types || []
  const modelIconKey = props.model.icon || props.model.vendor_icon
  const modelIcon = modelIconKey ? getLobeIcon(modelIconKey, 20) : null
  const initial = props.model.model_name?.charAt(0).toUpperCase() || '?'
  const isRecommended = Boolean(props.model.recommended)
  const isMaintenance = Boolean(props.model.maintenance)
  const isUnconfiguredTaskUsage = isUnconfiguredTaskUsageModel(model)
  const billingTime = useBillingTime(model.billing_expr)
  const currency = useSystemConfigStore((state) => state.config.currency)
  const dynamicPriceOptions = useMemo(
    () => ({
      now: billingTime === undefined ? undefined : new Date(billingTime),
      tokenUnit,
      showRechargePrice,
      priceRate,
      usdExchangeRate,
      groupRatioMultiplier: getDynamicDisplayGroupRatio(
        model,
        props.selectedGroup
      ),
    }),
    [
      model,
      props.selectedGroup,
      billingTime,
      tokenUnit,
      showRechargePrice,
      priceRate,
      usdExchangeRate,
    ]
  )
  const dynamicSummary = useMemo(
    () => getDynamicPricingSummary(model, dynamicPriceOptions),
    // Currency is read indirectly by the price formatter.
    // eslint-disable-next-line react-hooks/exhaustive-deps
    [model, dynamicPriceOptions, currency]
  )
  const dynamicEntries = dynamicSummary
    ? [
        ...dynamicSummary.primaryEntries.slice(
          0,
          dynamicSummary.providerCount ? 2 : undefined
        ),
        ...dynamicSummary.secondaryEntries.filter(
          (entry) => entry.field === 'cacheReadPrice' && entry.unit === 'token'
        ),
      ]
    : []
  const isSingleTaskPrice =
    dynamicSummary?.isTaskUsage &&
    !dynamicSummary.isSpecialExpression &&
    dynamicEntries.length === 1
  const pricingHeader = (
    <>
      <ModelBillingModeBadge
        model={props.model}
        appearance='caption'
        className={
          isSingleTaskPrice
            ? '[&>span]:overflow-visible [&>span]:whitespace-normal'
            : undefined
        }
      />
      {dynamicSummary?.providerCount && (
        <span className='text-muted-foreground text-[11px] break-words'>
          {t('{{count}} providers', {
            count: dynamicSummary.providerCount,
          })}
          {dynamicSummary.hasUnconfiguredProviders &&
            ` · ${t('Not configured for some providers')}`}
        </span>
      )}
    </>
  )
  let priceSummary: ReactNode
  if (dynamicSummary) {
    if (dynamicSummary.isSpecialExpression) {
      priceSummary = (
        <div className='col-span-full min-w-0'>
          <span className='text-warning'>
            {t('Special billing expression')}
          </span>
          <code className='text-muted-foreground mt-1 line-clamp-2 block font-mono text-xs break-all'>
            {dynamicSummary.rawExpression}
          </code>
        </div>
      )
    } else if (dynamicEntries.length > 0) {
      const isTaskPrice = dynamicSummary.isTaskUsage
      const taskTier = isTaskPrice &&
        dynamicSummary.tierCount > 1 &&
        dynamicSummary.tier?.label &&
        !dynamicSummary.primaryEntries.some(
          (entry) => entry.formattedRange
        ) && (
          <span className='text-muted-foreground col-span-full text-right text-xs [overflow-wrap:anywhere]'>
            ({dynamicSummary.tier.label})
          </span>
        )
      priceSummary = (
        <>
          {dynamicEntries.map((entry) => {
            const unitLabelKey = getDynamicPriceUnitLabelKey(entry)
            const unitLabel = taskUsageUnitLabel(
              entry,
              i18n.language,
              unitLabelKey ? t(unitLabelKey) : tokenUnitLabel
            )
            const label =
              entry.labelKind === 'schema'
                ? taskPriceLabel(
                    entry.description,
                    entry.shortLabel,
                    i18n.language
                  )
                : t(entry.shortLabel)
            const description = label && (
              <span className='text-muted-foreground text-[11px] break-words whitespace-normal'>
                {label}
              </span>
            )
            const price = (
              <span
                className={cn(
                  'font-mono text-[13px] font-semibold tabular-nums',
                  !isTaskPrice && 'flex flex-wrap items-baseline gap-x-1'
                )}
              >
                <span>{entry.formattedRange ?? entry.formatted}</span>
                <span
                  className={cn(
                    'text-muted-foreground text-[11px] font-normal',
                    !isTaskPrice && 'whitespace-nowrap'
                  )}
                >
                  {' '}
                  / {unitLabel}
                </span>
              </span>
            )
            if (isTaskPrice) {
              return (
                <div
                  key={entry.key}
                  className='col-span-full flex min-w-0 items-baseline justify-between gap-2'
                >
                  <div className='flex min-w-0 flex-col gap-0.5 [overflow-wrap:anywhere]'>
                    {isSingleTaskPrice && pricingHeader}
                    {description}
                  </div>
                  <div className='flex max-w-[60%] min-w-0 shrink-0 flex-col gap-0.5 text-right [overflow-wrap:anywhere]'>
                    {price}
                    {isSingleTaskPrice && taskTier}
                  </div>
                </div>
              )
            }
            return (
              <div key={entry.key} className='flex min-w-0 flex-col gap-0.5'>
                {description}
                {price}
              </div>
            )
          })}
          {dynamicSummary.isTimePricing && (
            <span className='text-muted-foreground col-span-full text-xs'>
              {t('Current period price')}
            </span>
          )}
          {dynamicSummary.isMixedBilling && (
            <span className='text-muted-foreground col-span-full text-xs'>
              {t('Token or per-call pricing')}
            </span>
          )}
          {!isSingleTaskPrice && taskTier}
          {dynamicSummary.taskSurcharge && (
            <TaskSurchargeNote
              surcharge={dynamicSummary.taskSurcharge}
              usageSchema={props.model.billing_usage_schema}
              className='col-span-full'
            />
          )}
        </>
      )
    } else {
      priceSummary = (
        <span className='text-muted-foreground col-span-full'>
          {dynamicSummary.hasUnconfiguredProviders
            ? t('Usage-based billing · price not configured')
            : t('Dynamic Pricing')}
        </span>
      )
    }
  } else if (isUnconfiguredTaskUsage) {
    priceSummary = (
      <span className='text-muted-foreground col-span-full'>
        {t('Usage-based billing · price not configured')}
      </span>
    )
  } else if (isTokenBased) {
    const prices: { type: PriceType; label: string }[] = [
      { type: 'input', label: t('Input') },
      { type: 'output', label: t('Output') },
      ...(model.cache_ratio != null
        ? [{ type: 'cache' as const, label: t('Cached') }]
        : []),
    ]
    priceSummary = prices.map((price) => (
      <div key={price.type} className='flex min-w-0 flex-col gap-0.5'>
        <span className='text-muted-foreground text-[11px]'>{price.label}</span>
        <span className='font-mono text-[13px] font-semibold tabular-nums'>
          {formatPrice(
            model,
            price.type,
            tokenUnit,
            showRechargePrice,
            priceRate,
            usdExchangeRate,
            props.selectedGroup
          )}
          <span className='text-muted-foreground text-[11px] font-normal'>
            {' '}
            / {tokenUnitLabel}
          </span>
        </span>
      </div>
    ))
  } else {
    priceSummary = (
      <div className='col-span-full flex min-w-0 flex-col gap-0.5'>
        <span className='font-mono text-[13px] font-semibold tabular-nums'>
          {formatRequestPrice(
            model,
            showRechargePrice,
            priceRate,
            usdExchangeRate,
            props.selectedGroup
          )}
          <span className='text-muted-foreground text-[11px] font-normal'>
            {' '}
            / {t('request')}
          </span>
        </span>
      </div>
    )
  }

  return (
    <Card
      size='sm'
      className={cn(
        'hover:ring-foreground/20 h-full min-w-0 gap-2 py-2.5 transition-colors',
        isRecommended &&
          !isMaintenance &&
          'border-amber-400/75 bg-gradient-to-br from-amber-50/90 via-amber-50/35 to-card shadow-sm ring-1 ring-amber-400/30 hover:ring-amber-500/50 dark:border-amber-500/50 dark:from-amber-950/35 dark:via-amber-950/15 dark:to-card dark:ring-amber-500/25',
        isMaintenance &&
          'border-destructive/50 bg-destructive/[0.04] dark:border-destructive/50 dark:bg-destructive/10'
      )}
    >
      <CardHeader className='flex flex-row items-start gap-2 px-3'>
        <div
          aria-hidden
          className='bg-muted/50 flex size-8 shrink-0 items-center justify-center rounded-md'
        >
          {modelIcon || (
            <span className='text-muted-foreground text-xs font-bold'>
              {initial}
            </span>
          )}
        </div>
        <div className='min-w-0 flex-1'>
          <div className='flex flex-wrap items-center gap-1'>
            <h3
              className={cn(
                'line-clamp-2 font-mono text-[13px] leading-snug font-semibold [overflow-wrap:anywhere]',
                isRecommended && 'text-amber-800 dark:text-amber-200'
              )}
              title={props.model.model_name}
            >
              {props.model.model_name}
            </h3>
            {isRecommended && (
              <span className='inline-flex shrink-0 items-center gap-0.5 rounded-full bg-amber-500/15 px-1.5 py-0.5 text-[10px] font-medium text-amber-700 ring-1 ring-amber-500/30 dark:bg-amber-400/15 dark:text-amber-300 dark:ring-amber-400/30'>
                <ThumbsUp aria-hidden className='size-2.5 fill-current' />
                {t('Priority Recommended')}
              </span>
            )}
            {isMaintenance && (
              <span className='bg-destructive/15 text-destructive ring-destructive/30 inline-flex shrink-0 items-center gap-0.5 rounded-full px-1.5 py-0.5 text-[10px] font-medium ring-1'>
                <Wrench aria-hidden className='size-2.5' />
                {t('(Under Maintenance)')}
              </span>
            )}
          </div>
          {props.model.vendor_name && (
            <p
              className='text-muted-foreground mt-0.5 truncate text-[11px]'
              title={props.model.vendor_name}
            >
              {props.model.vendor_name}
            </p>
          )}
          <YuanliuAvailabilityBadge
            model={props.model}
            availability={props.yuanliuAvailability ?? {}}
            isUnavailable={props.isYuanliuAvailabilityUnavailable}
            className='mt-0.5'
          />
          <SeedanceAvailabilityBadge
            model={props.model}
            availability={props.seedanceAvailability ?? {}}
            isUnavailable={props.isSeedanceAvailabilityUnavailable}
            className='mt-0.5'
          />
        </div>
        <div className='flex shrink-0 items-center gap-0.5'>
          {props.isAdmin && props.onToggleRecommend && (
            <Tooltip>
              <TooltipTrigger
                render={
                  <Button
                    type='button'
                    variant='ghost'
                    size='icon'
                    disabled={props.isTogglingRecommend}
                    aria-label={
                      isRecommended
                        ? t('Remove recommendation')
                        : t('Recommend and pin to top')
                    }
                    aria-pressed={isRecommended}
                    className={cn(
                      'size-6 shrink-0',
                      isRecommended
                        ? 'bg-amber-500/15 text-amber-600 hover:bg-amber-500/25 hover:text-amber-700 dark:text-amber-400 dark:hover:text-amber-300'
                        : 'text-muted-foreground hover:text-foreground'
                    )}
                    onClick={(event) => {
                      event.stopPropagation()
                      props.onToggleRecommend?.(
                        props.model.model_name,
                        !isRecommended
                      )
                    }}
                  >
                    <ThumbsUp
                      aria-hidden
                      className={cn('size-3', isRecommended && 'fill-current')}
                    />
                  </Button>
                }
              />
              <TooltipContent>
                <p>
                  {isRecommended
                    ? t('Remove recommendation')
                    : t('Recommend and pin to top')}
                </p>
              </TooltipContent>
            </Tooltip>
          )}
          {props.isAdmin && props.onToggleMaintenance && (
            <Tooltip>
              <TooltipTrigger
                render={
                  <Button
                    type='button'
                    variant='ghost'
                    size='icon'
                    disabled={props.isTogglingMaintenance}
                    aria-label={
                      isMaintenance
                        ? t('Exit maintenance mode')
                        : t('Put model under maintenance')
                    }
                    aria-pressed={isMaintenance}
                    className={cn(
                      'size-6 shrink-0',
                      isMaintenance
                        ? 'bg-destructive/15 text-destructive hover:bg-destructive/25 hover:text-destructive'
                        : 'text-muted-foreground hover:text-foreground'
                    )}
                    onClick={(event) => {
                      event.stopPropagation()
                      props.onToggleMaintenance?.(
                        props.model.model_name,
                        !isMaintenance
                      )
                    }}
                  >
                    <Wrench aria-hidden className='size-3' />
                  </Button>
                }
              />
              <TooltipContent>
                <p>
                  {isMaintenance
                    ? t('Exit maintenance mode')
                    : t('Put model under maintenance')}
                </p>
              </TooltipContent>
            </Tooltip>
          )}
          <CopyButton
            value={props.model.model_name}
            tooltip={t('Copy model name')}
            className='size-6'
            iconClassName='size-3'
          />
        </div>
      </CardHeader>
      <CardContent className='flex flex-1 flex-col gap-2 px-3'>
        <div className='flex min-w-0 flex-col gap-1'>
          <p className='text-muted-foreground line-clamp-2 text-xs leading-4 break-words'>
            {props.model.description || t('No description available.')}
          </p>
          {tags.length > 0 && (
            <div
              role='group'
              aria-label={t('Tags')}
              className='text-muted-foreground flex min-w-0 items-baseline gap-1 text-[11px]'
            >
              <span className='shrink-0'>{t('Tags')}</span>
              <span className='truncate' title={tags.join(', ')}>
                {tags.slice(0, 2).join(', ')}
              </span>
              {tags.length > 2 && (
                <span className='shrink-0' title={tags.slice(2).join(', ')}>
                  +{tags.length - 2}
                </span>
              )}
            </div>
          )}
        </div>
        <div
          role='group'
          aria-label={t('Pricing')}
          className='flex min-w-0 flex-col gap-1'
        >
          {!isSingleTaskPrice && pricingHeader}
          <div className='grid grid-cols-[repeat(auto-fit,minmax(76px,1fr))] gap-x-2 gap-y-1'>
            {priceSummary}
          </div>
        </div>
        {(groups.length > 0 || endpoints.length > 0) && (
          <dl
            className={cn(
              'grid min-w-0 grid-cols-2 gap-2 text-[11px]',
              (groups.length === 0 || endpoints.length === 0) && 'grid-cols-1'
            )}
          >
            {groups.length > 0 && (
              <div className='flex min-w-0 items-baseline gap-1'>
                <dt className='text-muted-foreground shrink-0'>
                  {t('Groups')}
                </dt>
                <dd className='flex min-w-0 items-baseline gap-1'>
                  <span className='truncate' title={groups.join(', ')}>
                    {groups[0]}
                  </span>
                  {groups.length > 1 && (
                    <span
                      className='text-muted-foreground shrink-0'
                      title={groups.slice(1).join(', ')}
                    >
                      +{groups.length - 1}
                    </span>
                  )}
                </dd>
              </div>
            )}
            {endpoints.length > 0 && (
              <div className='flex min-w-0 items-baseline gap-1'>
                <dt className='text-muted-foreground shrink-0'>
                  {t('Endpoints')}
                </dt>
                <dd className='flex min-w-0 items-baseline gap-1'>
                  <span className='truncate' title={endpoints.join(', ')}>
                    {endpoints.slice(0, 2).join(', ')}
                  </span>
                  {endpoints.length > 2 && (
                    <span
                      className='text-muted-foreground shrink-0'
                      title={endpoints.slice(2).join(', ')}
                    >
                      +{endpoints.length - 2}
                    </span>
                  )}
                </dd>
              </div>
            )}
          </dl>
        )}
      </CardContent>
      <CardFooter className='mt-auto border-0 bg-transparent px-3 pt-0 pb-2.5'>
        <ModelPerfBadge
          perf={props.perf}
          className='border-border/60 border-t pt-1.5'
        >
          <Button
            variant='ghost'
            size='sm'
            className='h-6 shrink-0 gap-0.5 px-1.5 text-[11px]'
            onClick={() => props.onClick(props.model.model_name || '')}
          >
            {t('Details')}
            <ChevronRight aria-hidden className='size-3' />
          </Button>
        </ModelPerfBadge>
      </CardFooter>
    </Card>
  )
})
