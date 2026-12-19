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
import { ArrowUpRight, Clapperboard } from 'lucide-react'
import { useTranslation } from 'react-i18next'

import { MANJU_CANVAS_URL } from '@/lib/constants'
import { cn } from '@/lib/utils'

/** 模型广场顶部右侧紧凑扁平的漫剧画布推广条。 */
export function ManjuCanvasBanner(props: { className?: string }) {
  const { t } = useTranslation()

  return (
    <a
      href={MANJU_CANVAS_URL}
      target='_blank'
      rel='noopener noreferrer'
      title='LoveTV 漫剧画布 - AI 图片与视频多模态创作画布'
      aria-label={`LoveTV ${t('Manju Canvas')} - ${MANJU_CANVAS_URL}`}
      className={cn(
        'group nav-manju-highlight relative flex min-h-10 w-full items-center justify-between gap-2.5 overflow-hidden rounded-lg px-3 py-1.5 text-left transition-all duration-200 hover:-translate-y-0.5 lg:w-auto lg:max-w-[520px]',
        props.className
      )}
    >
      <div className='relative flex min-w-0 items-center gap-2'>
        <span className='flex size-6 shrink-0 items-center justify-center rounded-md bg-gradient-to-br from-sky-500 via-indigo-500 to-fuchsia-500 text-white shadow-xs'>
          <Clapperboard aria-hidden className='size-3.5' />
        </span>
        <span className='nav-manju-gradient-text truncate text-sm font-semibold'>
          {t('Manju Canvas')}
        </span>
        <span className='shrink-0 rounded-full bg-sky-500/12 px-1.5 py-0.5 text-[10px] font-medium text-sky-700 dark:bg-sky-400/15 dark:text-sky-300'>
          {t('Manju Canvas Badge')}
        </span>
      </div>

      <div className='relative hidden items-center gap-1 md:inline-flex'>
        <span className='bg-background/75 text-muted-foreground rounded border px-1.5 py-0.5 text-[10px] font-medium whitespace-nowrap'>
          {t('Manju Canvas Tag Storyboard')}
        </span>
        <span className='bg-background/75 text-muted-foreground rounded border px-1.5 py-0.5 text-[10px] font-medium whitespace-nowrap'>
          {t('Manju Canvas Tag Direct')}
        </span>
      </div>

      <span className='relative inline-flex shrink-0 items-center gap-1 rounded-md bg-sky-600 px-2.5 py-1 text-xs font-medium whitespace-nowrap text-white shadow-xs transition-colors group-hover:bg-sky-500 dark:bg-sky-500 dark:group-hover:bg-sky-400'>
        {t('Open Canvas')}
        <ArrowUpRight
          aria-hidden
          className='size-3.5 transition-transform duration-200 group-hover:translate-x-0.5 group-hover:-translate-y-0.5'
        />
      </span>
    </a>
  )
}
