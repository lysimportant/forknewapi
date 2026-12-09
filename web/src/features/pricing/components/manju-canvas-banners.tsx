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
import { ArrowUpRight, Clapperboard, Layers, Sparkles } from 'lucide-react'
import { useTranslation } from 'react-i18next'

import { MANJU_CANVAS_URL } from '@/lib/constants'

/** 模型广场 PC 端左侧漫剧画布推广卡片。 */
export function ManjuCanvasLeftBanner() {
  const { t } = useTranslation()

  return (
    <a
      href={MANJU_CANVAS_URL}
      target='_blank'
      rel='noopener noreferrer'
      title='LoveTV 漫剧画布 - AI 图片与视频多模态创作画布'
      aria-label={`LoveTV ${t('Manju Canvas')} - ${MANJU_CANVAS_URL}`}
      className='group dark:from-card/90 relative block w-full overflow-hidden rounded-2xl border border-sky-200/80 bg-gradient-to-br from-white/90 via-sky-50/75 to-indigo-50/80 p-4 text-left shadow-sm backdrop-blur-md transition-all duration-200 hover:-translate-y-0.5 hover:border-sky-400/80 hover:shadow-md dark:border-sky-500/25 dark:via-sky-950/35 dark:to-indigo-950/40 dark:hover:border-sky-400/50'
    >
      <div
        aria-hidden
        className='pointer-events-none absolute -top-10 -right-10 size-28 rounded-full bg-sky-400/15 blur-2xl transition-opacity duration-200 group-hover:opacity-100 dark:bg-sky-400/10'
      />
      <div className='relative flex items-center justify-between gap-2'>
        <span className='inline-flex items-center gap-1 rounded-full bg-sky-500/10 px-2.5 py-0.5 text-[11px] font-medium text-sky-700 dark:bg-sky-400/15 dark:text-sky-300'>
          <Sparkles className='size-3' />
          {t('Manju Canvas Official Studio')}
        </span>
        <ArrowUpRight className='text-muted-foreground size-4 shrink-0 transition-transform duration-200 group-hover:translate-x-0.5 group-hover:-translate-y-0.5 group-hover:text-sky-600 dark:group-hover:text-sky-300' />
      </div>

      <div className='relative mt-2.5 flex items-center gap-2'>
        <span className='flex size-8 shrink-0 items-center justify-center rounded-xl bg-gradient-to-br from-sky-500 to-indigo-500 text-white shadow-xs'>
          <Clapperboard className='size-4' />
        </span>
        <div className='min-w-0'>
          <div className='text-foreground truncate text-base font-bold tracking-tight'>
            {t('Manju Canvas')}
          </div>
          <div className='text-muted-foreground truncate text-[11px]'>
            LoveTV · love.lolicon.beer
          </div>
        </div>
      </div>

      <p className='text-muted-foreground relative mt-2.5 line-clamp-2 text-xs leading-relaxed'>
        {t('Manju Canvas Left Desc')}
      </p>

      <div className='relative mt-3 flex items-center justify-between gap-2'>
        <div className='flex flex-wrap items-center gap-1.5'>
          <span className='bg-background/80 text-muted-foreground rounded-md border px-1.5 py-0.5 text-[10px] font-medium'>
            {t('Manju Canvas Tag Storyboard')}
          </span>
          <span className='bg-background/80 text-muted-foreground rounded-md border px-1.5 py-0.5 text-[10px] font-medium'>
            {t('Manju Canvas Tag Direct')}
          </span>
        </div>
        <span className='inline-flex shrink-0 items-center gap-1 rounded-lg bg-sky-600 px-2.5 py-1 text-xs font-medium text-white shadow-xs transition-colors group-hover:bg-sky-500 dark:bg-sky-500 dark:group-hover:bg-sky-400'>
          {t('Open Canvas')}
          <ArrowUpRight className='size-3.5' />
        </span>
      </div>
    </a>
  )
}

/** 模型广场 PC 端右侧漫剧画布快捷入口卡片。 */
export function ManjuCanvasRightBanner() {
  const { t } = useTranslation()

  return (
    <a
      href={MANJU_CANVAS_URL}
      target='_blank'
      rel='noopener noreferrer'
      title='LoveTV 漫剧画布 - AI 图片与视频多模态创作画布'
      aria-label={`LoveTV ${t('Manju Canvas')} - ${MANJU_CANVAS_URL}`}
      className='group dark:from-card/90 relative block w-[252px] overflow-hidden rounded-2xl border border-amber-200/85 bg-gradient-to-br from-white/90 via-amber-50/60 to-orange-50/75 p-4 text-left shadow-sm backdrop-blur-md transition-all duration-200 hover:-translate-y-0.5 hover:border-amber-400/80 hover:shadow-md dark:border-amber-500/25 dark:via-amber-950/30 dark:to-orange-950/35 dark:hover:border-amber-400/50'
    >
      <div
        aria-hidden
        className='pointer-events-none absolute -right-8 -bottom-8 size-24 rounded-full bg-amber-400/15 blur-2xl dark:bg-amber-400/10'
      />
      <div className='relative flex items-center justify-between gap-2'>
        <div className='flex min-w-0 items-center gap-2'>
          <span className='flex size-7 shrink-0 items-center justify-center rounded-lg bg-gradient-to-br from-amber-500 to-orange-500 text-white shadow-xs'>
            <Layers className='size-3.5' />
          </span>
          <span className='text-foreground truncate text-sm font-bold'>
            {t('Manju Canvas')}
          </span>
        </div>
        <span className='shrink-0 rounded-full bg-amber-500/15 px-2 py-0.5 text-[10px] font-semibold text-amber-700 dark:bg-amber-400/15 dark:text-amber-300'>
          {t('Manju Canvas Badge')}
        </span>
      </div>

      <p className='text-muted-foreground relative mt-2 text-xs leading-relaxed'>
        {t('Manju Canvas Right Desc')}
      </p>

      <div className='relative mt-3 flex items-center justify-between rounded-xl bg-amber-500/12 px-3 py-1.5 text-xs font-semibold text-amber-800 transition-colors group-hover:bg-amber-500 group-hover:text-white dark:bg-amber-400/15 dark:text-amber-200 dark:group-hover:bg-amber-500 dark:group-hover:text-slate-950'>
        <span>{t('Try Manju Canvas')}</span>
        <ArrowUpRight className='size-3.5 transition-transform duration-200 group-hover:translate-x-0.5 group-hover:-translate-y-0.5' />
      </div>
    </a>
  )
}
