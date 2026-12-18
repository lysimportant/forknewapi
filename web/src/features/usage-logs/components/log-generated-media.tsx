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
import { useQuery } from '@tanstack/react-query'
import { Check, Copy, ExternalLink, Image as ImageIcon } from 'lucide-react'
import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'

import { Button } from '@/components/ui/button'
import { Skeleton } from '@/components/ui/skeleton'

import { getTaskArtifacts } from '../api'
import type { GeneratedMediaItem } from '../types'
import { DetailSection } from './dialogs/log-detail-layout'

const AUTH_GATED_VIDEO_PROXY_PATTERN =
  /\/v1\/videos\/[^/]+\/content(?:[?#]|$)/i

function isSafeHttpUrl(raw: string): boolean {
  const trimmed = raw.trim()
  return /^https?:\/\/\S+$/i.test(trimmed)
}

function isPreviewableMediaUrl(raw: string): boolean {
  return isSafeHttpUrl(raw) && !AUTH_GATED_VIDEO_PROXY_PATTERN.test(raw.trim())
}

function MediaItemCard(props: { item: GeneratedMediaItem; index: number }) {
  const { t } = useTranslation()
  const { item, index } = props
  const [copied, setCopied] = useState(false)

  const handleCopy = async () => {
    try {
      await navigator.clipboard.writeText(item.url)
      setCopied(true)
      toast.success(t('Copied'))
      window.setTimeout(() => setCopied(false), 1500)
    } catch {
      toast.error(t('Copy failed'))
    }
  }

  return (
    <div className='bg-background/70 flex min-w-0 flex-col overflow-hidden rounded-lg border'>
      <div className='bg-muted/30 flex h-40 w-full items-center justify-center overflow-hidden p-1.5'>
        {item.type === 'image' ? (
          <a
            href={item.url}
            target='_blank'
            rel='noopener noreferrer'
            className='flex h-full w-full items-center justify-center'
            title={t('Open in new tab')}
          >
            <img
              src={item.url}
              alt={`${t('Image')} ${index + 1}`}
              loading='lazy'
              className='max-h-full max-w-full rounded object-contain transition-transform hover:scale-[1.02]'
            />
          </a>
        ) : item.type === 'video' ? (
          <video
            src={item.url}
            controls
            preload='metadata'
            className='max-h-full max-w-full rounded bg-black object-contain'
          />
        ) : item.type === 'audio' ? (
          <audio src={item.url} controls className='w-full px-2' />
        ) : (
          <a
            href={item.url}
            target='_blank'
            rel='noopener noreferrer'
            className='text-primary text-xs underline'
          >
            {t('Open in new tab')}
          </a>
        )}
      </div>
      <div className='flex items-center gap-1 border-t px-2 py-1.5'>
        <a
          href={item.url}
          target='_blank'
          rel='noopener noreferrer'
          className='text-muted-foreground hover:text-foreground min-w-0 flex-1 truncate font-mono text-[11px] hover:underline'
          title={item.url}
        >
          {item.url}
        </a>
        <Button
          type='button'
          variant='ghost'
          size='icon-sm'
          className='size-6 shrink-0'
          title={t('Open in new tab')}
          aria-label={t('Open in new tab')}
          onClick={() =>
            window.open(item.url, '_blank', 'noopener,noreferrer')
          }
        >
          <ExternalLink className='size-3.5' aria-hidden='true' />
        </Button>
        <Button
          type='button'
          variant='ghost'
          size='icon-sm'
          className='size-6 shrink-0'
          title={t('Copy link')}
          aria-label={t('Copy link')}
          onClick={() => void handleCopy()}
        >
          {copied ? (
            <Check className='size-3.5 text-emerald-600' aria-hidden='true' />
          ) : (
            <Copy className='size-3.5' aria-hidden='true' />
          )}
        </Button>
      </div>
    </div>
  )
}

export function LogGeneratedMedia(props: {
  items?: GeneratedMediaItem[]
  taskId?: string
  isTask?: boolean
  resultDiscarded?: boolean
  open: boolean
}) {
  const { t } = useTranslation()
  const inlineItems = (props.items ?? []).filter(
    (item) =>
      item && typeof item.url === 'string' && isPreviewableMediaUrl(item.url)
  )
  const shouldFetchArtifacts =
    props.open &&
    inlineItems.length === 0 &&
    props.isTask === true &&
    Boolean(props.taskId) &&
    props.resultDiscarded !== true

  const artifactsQuery = useQuery({
    queryKey: ['usage-logs', 'detail-task-artifacts', props.taskId],
    queryFn: () => getTaskArtifacts(props.taskId!),
    enabled: shouldFetchArtifacts,
    retry: false,
    staleTime: 30_000,
  })

  const fetchedItems: GeneratedMediaItem[] = (
    artifactsQuery.data?.artifacts ?? []
  )
    .filter(
      (artifact) =>
        typeof artifact.content_url === 'string' &&
        isSafeHttpUrl(artifact.content_url)
    )
    .map((artifact) => ({
      type: artifact.type,
      url: artifact.content_url,
    }))

  if (fetchedItems.length === 0) {
    const legacyUrl = artifactsQuery.data?.legacyContentUrl
    if (typeof legacyUrl === 'string' && isSafeHttpUrl(legacyUrl)) {
      fetchedItems.push({ type: 'video', url: legacyUrl })
    }
    for (const clip of artifactsQuery.data?.legacyAudioClips ?? []) {
      if (
        clip &&
        typeof clip.audio_url === 'string' &&
        isSafeHttpUrl(clip.audio_url)
      ) {
        fetchedItems.push({ type: 'audio', url: clip.audio_url })
      }
    }
  }

  const items = inlineItems.length > 0 ? inlineItems : fetchedItems

  if (shouldFetchArtifacts && artifactsQuery.isLoading) {
    return (
      <DetailSection
        icon={<ImageIcon className='size-3.5' aria-hidden='true' />}
        iconTone='info'
        label={t('Generated Media')}
      >
        <div className='grid grid-cols-1 gap-2.5 sm:grid-cols-2'>
          <Skeleton className='h-44 w-full rounded-lg' />
          <Skeleton className='h-44 w-full rounded-lg' />
        </div>
      </DetailSection>
    )
  }

  if (items.length === 0) return null

  return (
    <DetailSection
      icon={<ImageIcon className='size-3.5' aria-hidden='true' />}
      iconTone='info'
      label={`${t('Generated Media')} (${items.length})`}
    >
      <div className='grid grid-cols-1 gap-2.5 sm:grid-cols-2 md:grid-cols-3'>
        {items.map((item, index) => (
          <MediaItemCard key={`${item.url}-${index}`} item={item} index={index} />
        ))}
      </div>
    </DetailSection>
  )
}
