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
import { useMutation, useQueryClient } from '@tanstack/react-query'
import { useCallback, useEffect, useMemo, useState } from 'react'
import { toast } from 'sonner'
import { useTranslation } from 'react-i18next'

import { PublicLayout } from '@/components/layout'
import { ROLE } from '@/lib/roles'
import { requireServerSuccess } from '@/lib/server-error-message'
import { useAuthStore } from '@/stores/auth-store'
import { PageTransition } from '@/components/page-transition'

import {
  LoadingSkeleton,
  EmptyState,
  SearchBar,
  PricingTable,
  PricingSidebar,
  PricingToolbar,
  ModelCardGrid,
  ModelDetailsDrawer,
  ManjuCanvasBanner,
} from './components'
import { updateMaintenanceModel, updateRecommendedModel } from './api'
import type { PricingData } from './types'
import { ENDPOINT_TYPES, EXCLUDED_GROUPS, VIEW_MODES } from './constants'
import { useFilters } from './hooks/use-filters'
import { usePricingData } from './hooks/use-pricing-data'
import { useSeedanceAvailability } from './hooks/use-seedance-availability'
import { useVisibleModels } from './hooks/use-visible-models'
import { useYuanliuAvailability } from './hooks/use-yuanliu-availability'
import { isSeedanceModel } from './lib/seedance-model'
import { isYuanliuModel } from './lib/yuanliu-model'

export function Pricing() {
  const { t } = useTranslation()
  const [selectedModelName, setSelectedModelName] = useState<string | null>(
    null
  )
  const queryClient = useQueryClient()
  const isAdmin = useAuthStore((state) => (state.auth.user?.role ?? 0) >= ROLE.ADMIN)
  const recommendMutation = useMutation({
    mutationFn: async (vars: { modelName: string; recommended: boolean }) =>
      requireServerSuccess(
        await updateRecommendedModel(vars.modelName, vars.recommended)
      ),
    onSuccess: (response, vars) => {
      const nextRecommended = response.data?.recommended_models
      if (nextRecommended) {
        queryClient.setQueryData<PricingData>(['pricing'], (prev) =>
          prev ? { ...prev, recommended_models: nextRecommended } : prev
        )
      }
      void queryClient.invalidateQueries({ queryKey: ['pricing'] })
      toast.success(
        vars.recommended
          ? t('Model pinned as recommended')
          : t('Model recommendation removed')
      )
    },
    onError: (err) => {
      toast.error(
        err instanceof Error && err.message
          ? err.message
          : t('Failed to update model recommendation')
      )
    },
  })
  const handleToggleRecommend = useCallback(
    (modelName: string, recommended: boolean) => {
      recommendMutation.mutate({ modelName, recommended })
    },
    [recommendMutation]
  )
  const maintenanceMutation = useMutation({
    mutationFn: async (vars: { modelName: string; maintenance: boolean }) =>
      requireServerSuccess(
        await updateMaintenanceModel(vars.modelName, vars.maintenance)
      ),
    onSuccess: (response, vars) => {
      const nextMaintenance = response.data?.maintenance_models
      if (nextMaintenance) {
        queryClient.setQueryData<PricingData>(['pricing'], (prev) =>
          prev ? { ...prev, maintenance_models: nextMaintenance } : prev
        )
      }
      void queryClient.invalidateQueries({ queryKey: ['pricing'] })
      toast.success(
        vars.maintenance
          ? t('Model set to maintenance mode')
          : t('Model maintenance mode removed')
      )
    },
    onError: (err) => {
      toast.error(
        err instanceof Error && err.message
          ? err.message
          : t('Failed to update model maintenance status')
      )
    },
  })
  const handleToggleMaintenance = useCallback(
    (modelName: string, maintenance: boolean) => {
      maintenanceMutation.mutate({ modelName, maintenance })
    },
    [maintenanceMutation]
  )

  const {
    models,
    vendors,
    groupRatio,
    usableGroup,
    endpointMap,
    autoGroups,
    modelOrder,
    isLoading,
    priceRate,
    usdExchangeRate,
  } = usePricingData()
  const yuanliuQuery = useYuanliuAvailability()
  const seedanceQuery = useSeedanceAvailability()
  const seedanceAvailability = seedanceQuery.data?.data?.models ?? {}
  const yuanliuAvailability = yuanliuQuery.data?.data?.models ?? {}
  const hasYuanliuModels = (models ?? []).some((model) =>
    isYuanliuModel(model, yuanliuAvailability)
  )
  const hasSeedanceModels = (models ?? []).some((model) =>
    isSeedanceModel(model, seedanceAvailability)
  )
  const visibleModels = useVisibleModels(
    models,
    yuanliuAvailability,
    yuanliuQuery.isError,
    seedanceAvailability,
    seedanceQuery.isError
  )

  const {
    searchInput,
    sortBy,
    vendorFilter,
    groupFilter,
    quotaTypeFilter,
    endpointTypeFilter,
    tagFilter,
    tokenUnit,
    viewMode,
    showRechargePrice,
    setSearchInput,
    setSortBy,
    setVendorFilter,
    setGroupFilter,
    setQuotaTypeFilter,
    setEndpointTypeFilter,
    setTagFilter,
    setTokenUnit,
    setViewMode,
    setShowRechargePrice,
    filteredModels,
    hasActiveFilters,
    activeFilterCount,
    availableTags,
    clearFilters,
    clearSearch,
  } = useFilters(visibleModels, modelOrder)

  const handleModelClick = useCallback((modelName: string) => {
    setSelectedModelName(modelName)
  }, [])

  const selectedModel = useMemo(
    () =>
      selectedModelName
        ? visibleModels.find(
            (model) => model.model_name === selectedModelName
          ) || null
        : null,
    [visibleModels, selectedModelName]
  )

  // 模型隐藏后撤销用户的详情选择，恢复供给时不会意外重新打开。
  useEffect(() => {
    if (selectedModelName && !selectedModel) setSelectedModelName(null)
  }, [selectedModelName, selectedModel])

  const availableGroups = useMemo(
    () =>
      Object.keys(usableGroup || {}).filter(
        (g) => !EXCLUDED_GROUPS.includes(g)
      ),
    [usableGroup]
  )

  const handleClearAll = useCallback(() => {
    clearFilters()
    clearSearch()
  }, [clearFilters, clearSearch])

  const groupByVideoPlugin =
    endpointTypeFilter === ENDPOINT_TYPES.OPENAI_VIDEO ||
    ['video', 'video group', '视频', '视频分组', '視頻', '視頻分組'].includes(
      groupFilter.trim().toLowerCase()
    )

  const renderPricingContent = () => {
    if (filteredModels.length === 0) {
      return (
        <EmptyState
          searchQuery={searchInput}
          hasActiveFilters={hasActiveFilters}
          onClearFilters={handleClearAll}
        />
      )
    }

    if (viewMode === VIEW_MODES.CARD) {
      return (
        <ModelCardGrid
          models={filteredModels}
          onModelClick={handleModelClick}
          isAdmin={isAdmin}
          togglingRecommendModel={
            recommendMutation.isPending
              ? recommendMutation.variables?.modelName
              : undefined
          }
          onToggleRecommend={handleToggleRecommend}
          togglingMaintenanceModel={
            maintenanceMutation.isPending
              ? maintenanceMutation.variables?.modelName
              : undefined
          }
          onToggleMaintenance={handleToggleMaintenance}
          priceRate={priceRate}
          usdExchangeRate={usdExchangeRate}
          tokenUnit={tokenUnit}
          showRechargePrice={showRechargePrice}
          selectedGroup={groupFilter}
          groupByVideoPlugin={groupByVideoPlugin}
          yuanliuAvailability={yuanliuAvailability}
          isYuanliuAvailabilityUnavailable={yuanliuQuery.isError}
          seedanceAvailability={seedanceAvailability}
          isSeedanceAvailabilityUnavailable={seedanceQuery.isError}
        />
      )
    }

    return (
      <PricingTable
        models={filteredModels}
        priceRate={priceRate}
        usdExchangeRate={usdExchangeRate}
        tokenUnit={tokenUnit}
        showRechargePrice={showRechargePrice}
        selectedGroup={groupFilter}
        groupByVideoPlugin={groupByVideoPlugin}
        onModelClick={handleModelClick}
        yuanliuAvailability={yuanliuAvailability}
        isYuanliuAvailabilityUnavailable={yuanliuQuery.isError}
        seedanceAvailability={seedanceAvailability}
        isSeedanceAvailabilityUnavailable={seedanceQuery.isError}
      />
    )
  }

  if (isLoading) {
    return (
      <PublicLayout showMainContainer={false}>
        <div className='mx-auto w-full max-w-[1920px] px-3 pt-16 pb-8 sm:px-5 sm:pt-18 sm:pb-10 xl:px-6'>
          <LoadingSkeleton viewMode={viewMode} />
        </div>
      </PublicLayout>
    )
  }

  return (
    <PublicLayout showMainContainer={false}>
      <div className='relative'>
        <div
          aria-hidden
          className='pointer-events-none absolute inset-x-0 top-0 h-[600px] opacity-20 dark:opacity-[0.10]'
          style={{
            background: [
              'radial-gradient(ellipse 60% 50% at 20% 20%, oklch(0.72 0.18 250 / 80%) 0%, transparent 70%)',
              'radial-gradient(ellipse 50% 40% at 80% 15%, oklch(0.65 0.15 200 / 60%) 0%, transparent 70%)',
              'radial-gradient(ellipse 40% 35% at 50% 70%, oklch(0.70 0.12 280 / 40%) 0%, transparent 70%)',
            ].join(', '),
            maskImage:
              'linear-gradient(to bottom, black 40%, transparent 100%)',
            WebkitMaskImage:
              'linear-gradient(to bottom, black 40%, transparent 100%)',
          }}
        />
        <PageTransition className='relative mx-auto w-full max-w-[1920px] px-3 pt-16 pb-8 sm:px-5 sm:pt-18 sm:pb-10 xl:px-6'>
          <header className='mb-3 flex flex-col gap-2 pt-2 sm:mb-4 lg:flex-row lg:items-center lg:gap-3'>
            <h1 className='sr-only'>{t('Model Square')}</h1>
            <SearchBar
              value={searchInput}
              onChange={setSearchInput}
              onClear={clearSearch}
              placeholder={t(
                'Search model name, provider, endpoint, or tag...'
              )}
              className='min-w-0 flex-1'
            />
            <ManjuCanvasBanner className='shrink-0' />
          </header>

          <div className='grid gap-3 xl:grid-cols-[196px_minmax(0,1fr)]'>
            <PricingSidebar
              quotaTypeFilter={quotaTypeFilter}
              endpointTypeFilter={endpointTypeFilter}
              vendorFilter={vendorFilter}
              groupFilter={groupFilter}
              tagFilter={tagFilter}
              onQuotaTypeChange={setQuotaTypeFilter}
              onEndpointTypeChange={setEndpointTypeFilter}
              onVendorChange={setVendorFilter}
              onGroupChange={setGroupFilter}
              onTagChange={setTagFilter}
              vendors={vendors || []}
              groups={availableGroups}
              groupRatios={groupRatio}
              tags={availableTags}
              models={visibleModels}
              hasActiveFilters={hasActiveFilters}
              onClearFilters={clearFilters}
              className='hover-scrollbar sticky top-20 hidden max-h-[calc(100dvh-6rem)] self-start overflow-y-auto xl:block'
            />

            <main className='min-w-0 space-y-3'>
              <PricingToolbar
                filteredCount={filteredModels.length}
                totalCount={visibleModels.length}
                sortBy={sortBy}
                onSortChange={setSortBy}
                tokenUnit={tokenUnit}
                onTokenUnitChange={setTokenUnit}
                showRechargePrice={showRechargePrice}
                onRechargePriceChange={setShowRechargePrice}
                viewMode={viewMode}
                onViewModeChange={setViewMode}
                quotaTypeFilter={quotaTypeFilter}
                endpointTypeFilter={endpointTypeFilter}
                vendorFilter={vendorFilter}
                groupFilter={groupFilter}
                tagFilter={tagFilter}
                onQuotaTypeChange={setQuotaTypeFilter}
                onEndpointTypeChange={setEndpointTypeFilter}
                onVendorChange={setVendorFilter}
                onGroupChange={setGroupFilter}
                onTagChange={setTagFilter}
                vendors={vendors || []}
                groups={availableGroups}
                groupRatios={groupRatio}
                tags={availableTags}
                models={visibleModels}
                hasActiveFilters={hasActiveFilters}
                activeFilterCount={activeFilterCount}
                onClearFilters={clearFilters}
                hasCatalogModels={hasYuanliuModels || hasSeedanceModels}
                isReloadingCatalogAvailability={
                  yuanliuQuery.isFetching || seedanceQuery.isFetching
                }
                onReloadCatalogAvailability={() => {
                  if (hasYuanliuModels) void yuanliuQuery.refetch()
                  if (hasSeedanceModels) void seedanceQuery.refetch()
                }}
              />

              {renderPricingContent()}
            </main>
          </div>

          {selectedModel && (
            <ModelDetailsDrawer
              open={Boolean(selectedModel)}
              onOpenChange={(open) => {
                if (!open) setSelectedModelName(null)
              }}
              model={selectedModel}
              groupRatio={groupRatio || {}}
              usableGroup={usableGroup || {}}
              endpointMap={
                (endpointMap as Record<
                  string,
                  { path?: string; method?: string }
                >) || {}
              }
              autoGroups={autoGroups || []}
              priceRate={priceRate ?? 1}
              usdExchangeRate={usdExchangeRate ?? 1}
              tokenUnit={tokenUnit}
              showRechargePrice={showRechargePrice}
              yuanliuAvailability={yuanliuAvailability}
              isYuanliuAvailabilityUnavailable={yuanliuQuery.isError}
              seedanceAvailability={seedanceAvailability}
              isSeedanceAvailabilityUnavailable={seedanceQuery.isError}
            />
          )}
        </PageTransition>
      </div>
    </PublicLayout>
  )
}
