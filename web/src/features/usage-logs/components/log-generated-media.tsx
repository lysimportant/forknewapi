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
import { isAxiosError } from 'axios'
import { Check, Copy, ExternalLink, Image as ImageIcon } from 'lucide-react'
import { useEffect, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'

import { LoadingState } from '@/components/loading-state'
import { Alert, AlertDescription } from '@/components/ui/alert'
import { Button } from '@/components/ui/button'
import { Skeleton } from '@/components/ui/skeleton'
import { api } from '@/lib/api'
import { cn } from '@/lib/utils'

import { getTaskArtifacts } from '../api'
import {
  isPreviewableLogMedia,
  isPrivateLogImage,
  isSafeHttpUrl,
} from '../lib/generated-media-url'
import type { GeneratedMediaItem } from '../types'
import { DetailSection } from './dialogs/log-detail-layout'

const privateImageMimeTypes = new Set([
  'image/png',
  'image/jpeg',
  'image/webp',
  'image/gif',
])

type PrivateImagePreviewState =
  | { status: 'loading' | 'unavailable' | 'failed' }
  | { status: 'ready'; src: string }

function PrivateImagePreview(props: {
  url: string
  alt: string
  className: string
}) {
  const { t } = useTranslation()
  const [preview, setPreview] = useState<PrivateImagePreviewState>({
    status: 'loading',
  })

  useEffect(() => {
    const controller = new AbortController()
    let objectUrl: string | undefined
    // Each open details dialog owns its request and its temporary URL.
    void api
      .get<Blob>(props.url, {
        responseType: 'blob',
        signal: controller.signal,
        disableDuplicate: true,
        skipErrorHandler: true,
      })
      .then(({ data }) => {
        if (controller.signal.aborted) return
        if (
          !(data instanceof Blob) ||
          !data.size ||
          !privateImageMimeTypes.has(
            data.type.split(';', 1)[0].trim().toLowerCase()
          )
        ) {
          setPreview({ status: 'failed' })
          return
        }
        objectUrl = URL.createObjectURL(data)
        setPreview({ status: 'ready', src: objectUrl })
      })
      .catch((error: unknown) => {
        if (controller.signal.aborted) return
        setPreview({
          status:
            isAxiosError(error) && error.response?.status === 404
              ? 'unavailable'
              : 'failed',
        })
      })
    return () => {
      controller.abort()
      if (objectUrl) URL.revokeObjectURL(objectUrl)
    }
  }, [props.url])

  if (preview.status === 'loading') {
    return (
      <div role='status'>
        <LoadingState inline size='sm' message={t('Loading...')} />
      </div>
    )
  }
  if (preview.status === 'ready') {
    return (
      <img
        src={preview.src}
        alt={props.alt}
        className={props.className}
        onError={() => setPreview({ status: 'failed' })}
      />
    )
  }
  return (
    <Alert className='mx-2 w-auto text-center'>
      <AlertDescription>
        {preview.status === 'unavailable'
          ? t('Preview unavailable')
          : t('Failed to load image')}
      </AlertDescription>
    </Alert>
  )
}

function MediaItemCard(props: {
  item: GeneratedMediaItem
  index: number
  isSingle: boolean
}) {
  const { t } = useTranslation()
  const [copied, setCopied] = useState(false)
  const isVideo = props.item.type === 'video'
  const isAudio = props.item.type === 'audio'
  const isPrivate = isPrivateLogImage(props.item)

  let mediaFrameClassName =
    'bg-muted/30 flex h-44 w-full items-center justify-center overflow-hidden p-1.5'
  if (isVideo) {
    mediaFrameClassName = cn(
      'flex aspect-video w-full items-center justify-center overflow-hidden bg-black',
      props.isSingle ? 'max-h-[420px] min-h-64' : 'min-h-48'
    )
  } else if (isAudio) {
    mediaFrameClassName =
      'bg-muted/30 flex min-h-20 w-full items-center justify-center overflow-hidden px-3 py-4'
  } else if (props.isSingle && props.item.type === 'image') {
    mediaFrameClassName =
      'bg-muted/30 flex max-h-[420px] min-h-64 w-full items-center justify-center overflow-hidden p-2'
  }

  const cardClassName =
    'bg-background/70 flex min-w-0 flex-col overflow-hidden rounded-lg border'
  const imageAlt = `${t('Image')} ${props.index + 1}`
  const imageClassName = cn(
    'max-w-full rounded object-contain',
    props.isSingle ? 'max-h-[404px]' : 'max-h-full'
  )
  if (isPrivate) {
    return (
      <div className={cardClassName}>
        <div className={mediaFrameClassName}>
          <PrivateImagePreview
            url={props.item.url}
            alt={imageAlt}
            className={imageClassName}
          />
        </div>
      </div>
    )
  }

  const handleCopy = async () => {
    try {
      await navigator.clipboard.writeText(props.item.url)
      setCopied(true)
      toast.success(t('Copied'))
      window.setTimeout(() => setCopied(false), 1500)
    } catch {
      toast.error(t('Copy failed'))
    }
  }

  let previewContent = (
    <a
      href={props.item.url}
      target='_blank'
      rel='noopener noreferrer'
      className='text-primary text-xs underline'
    >
      {t('Open in new tab')}
    </a>
  )
  if (props.item.type === 'image') {
    previewContent = (
      <a
        href={props.item.url}
        target='_blank'
        rel='noopener noreferrer'
        className='flex h-full w-full items-center justify-center'
        title={t('Open in new tab')}
      >
        <img
          src={props.item.url}
          alt={imageAlt}
          loading='lazy'
          className={cn(
            imageClassName,
            'transition-transform hover:scale-[1.02]'
          )}
        />
      </a>
    )
  } else if (isVideo) {
    previewContent = (
      <video
        src={props.item.url}
        controls
        playsInline
        preload='metadata'
        className='h-full w-full bg-black object-contain'
      />
    )
  } else if (isAudio) {
    previewContent = (
      <audio src={props.item.url} controls className='w-full px-2' />
    )
  }

  return (
    <div className={cardClassName}>
      <div className={mediaFrameClassName}>{previewContent}</div>
      <div className='flex items-center gap-1 border-t px-2 py-1.5'>
        <a
          href={props.item.url}
          target='_blank'
          rel='noopener noreferrer'
          className='text-muted-foreground hover:text-foreground min-w-0 flex-1 truncate font-mono text-[11px] hover:underline'
          title={props.item.url}
        >
          {props.item.url}
        </a>
        <Button
          type='button'
          variant='ghost'
          size='icon-sm'
          className='size-6 shrink-0'
          title={t('Open in new tab')}
          aria-label={t('Open in new tab')}
          onClick={() =>
            window.open(props.item.url, '_blank', 'noopener,noreferrer')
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
  const inlineItems = (props.items ?? []).filter(isPreviewableLogMedia)
  const shouldFetchArtifacts =
    props.open &&
    inlineItems.length === 0 &&
    props.isTask === true &&
    Boolean(props.taskId) &&
    props.resultDiscarded !== true

  const artifactsQuery = useQuery({
    queryKey: ['usage-logs', 'detail-task-artifacts', props.taskId],
    queryFn: () => getTaskArtifacts(props.taskId ?? ''),
    enabled: shouldFetchArtifacts,
    retry: false,
    staleTime: 30_000,
  })

  if (!props.open) return null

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
        <Skeleton className='aspect-video max-h-72 w-full rounded-lg' />
      </DetailSection>
    )
  }

  if (items.length === 0) return null

  const hasVideo = items.some((item) => item.type === 'video')
  let gridClassName = 'grid grid-cols-1 gap-2.5 sm:grid-cols-2 md:grid-cols-3'
  if (items.length === 1) {
    gridClassName = 'grid grid-cols-1 gap-3'
  } else if (items.length === 2 || hasVideo) {
    gridClassName = 'grid grid-cols-1 gap-3 sm:grid-cols-2'
  }

  const itemKeyCounts = new Map<string, number>()

  return (
    <DetailSection
      icon={<ImageIcon className='size-3.5' aria-hidden='true' />}
      iconTone='info'
      label={`${t('Generated Media')} (${items.length})`}
    >
      <div className={gridClassName}>
        {items.map((item, index) => {
          const baseKey = `${item.type}:${item.url}`
          const occurrence = (itemKeyCounts.get(baseKey) ?? 0) + 1
          itemKeyCounts.set(baseKey, occurrence)
          const itemKey =
            occurrence === 1 ? baseKey : `${baseKey}#${occurrence}`
          return (
            <MediaItemCard
              key={itemKey}
              item={item}
              index={index}
              isSingle={items.length === 1}
            />
          )
        })}
      </div>
    </DetailSection>
  )
}
