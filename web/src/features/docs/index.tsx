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
import { Link } from '@tanstack/react-router'
import {
  BookOpen,
  Film,
  Image as ImageIcon,
  Info,
  KeyRound,
} from 'lucide-react'
import { useMemo } from 'react'
import { useTranslation } from 'react-i18next'

import { CopyButton } from '@/components/copy-button'
import { PublicLayout } from '@/components/layout'
import { Footer } from '@/components/layout/components/footer'
import { Alert, AlertDescription, AlertTitle } from '@/components/ui/alert'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import {
  Card,
  CardContent,
  CardDescription,
  CardHeader,
  CardTitle,
} from '@/components/ui/card'
import { Tabs, TabsContent, TabsList, TabsTrigger } from '@/components/ui/tabs'

import { CodeExampleCard } from './components/code-example-card'
import { ParamTable } from './components/param-table'
import {
  IMAGE_CREATE_PARAMS,
  VIDEO_CREATE_PARAMS,
  buildImageEditCurlExample,
  buildImageGenerateCurlExample,
  buildImageReferenceCurlExample,
  buildModelsCurlExample,
  buildVideoCreateCurlExample,
  buildVideoFramesCurlExample,
  buildVideoPollCurlExample,
  buildVideoResponseExample,
  normalizeBaseUrl,
} from './lib/examples'

export function DocsPage() {
  const { t } = useTranslation()
  const baseUrl = useMemo(
    () =>
      normalizeBaseUrl(
        typeof window !== 'undefined' ? window.location.origin : ''
      ),
    []
  )

  return (
    <PublicLayout showMainContainer={false}>
      <main className='mx-auto max-w-5xl space-y-8 px-4 pt-24 pb-16 sm:px-6'>
        <section className='space-y-3'>
          <div className='flex flex-wrap items-center gap-2'>
            <Badge variant='secondary' className='gap-1.5'>
              <BookOpen className='size-3.5' aria-hidden='true' />
              <span>{t('Unified OpenAI-Compatible Format')}</span>
            </Badge>
          </div>
          <h1 className='text-3xl font-bold tracking-tight'>
            {t('Integration Docs')}
          </h1>
          <p className='text-muted-foreground max-w-3xl text-sm leading-relaxed sm:text-base'>
            {t(
              'All video and image models or plugins on this gateway share the same unified request format. Switch models simply by changing the model field without writing separate integrations for each provider.'
            )}
          </p>
        </section>

        <Card>
          <CardHeader>
            <CardTitle className='text-lg'>{t('Quick Start')}</CardTitle>
            <CardDescription>
              {t(
                'Use your API key in the Authorization header and call the unified endpoints below.'
              )}
            </CardDescription>
          </CardHeader>
          <CardContent className='space-y-4'>
            <div className='grid gap-4 md:grid-cols-2'>
              <div className='border-border/60 bg-muted/30 flex items-center justify-between gap-2 rounded-lg border p-3.5'>
                <div className='min-w-0 space-y-1'>
                  <p className='text-muted-foreground text-xs font-medium'>
                    {t('Base URL')}
                  </p>
                  <p className='truncate font-mono text-sm font-medium'>
                    {baseUrl}
                  </p>
                </div>
                <CopyButton
                  value={baseUrl}
                  variant='outline'
                  size='sm'
                  className='h-8 gap-1.5 px-2.5 text-xs'
                  iconClassName='size-3.5'
                >
                  <span>{t('Copy')}</span>
                </CopyButton>
              </div>

              <div className='border-border/60 bg-muted/30 flex items-center justify-between gap-2 rounded-lg border p-3.5'>
                <div className='min-w-0 space-y-1'>
                  <p className='text-muted-foreground text-xs font-medium'>
                    {t('Authentication Header')}
                  </p>
                  <p className='truncate font-mono text-sm font-medium'>
                    Authorization: Bearer sk-your-api-key
                  </p>
                </div>
                <CopyButton
                  value='Authorization: Bearer sk-your-api-key'
                  variant='outline'
                  size='sm'
                  className='h-8 gap-1.5 px-2.5 text-xs'
                  iconClassName='size-3.5'
                >
                  <span>{t('Copy')}</span>
                </CopyButton>
              </div>
            </div>

            <div className='flex flex-wrap items-center gap-2'>
              <Button
                variant='outline'
                size='sm'
                render={<Link to='/pricing' />}
              >
                {t('View Model Square')}
              </Button>
              <Button variant='outline' size='sm' render={<Link to='/keys' />}>
                <KeyRound className='size-3.5' aria-hidden='true' />
                <span>{t('Manage API Keys')}</span>
              </Button>
            </div>

            <CodeExampleCard
              title={t('List Available Models')}
              method='GET'
              endpoint='/v1/models'
              code={buildModelsCurlExample(baseUrl)}
            />
          </CardContent>
        </Card>

        <Tabs defaultValue='video' className='space-y-6'>
          <TabsList className='grid w-full max-w-md grid-cols-2'>
            <TabsTrigger value='video' className='gap-1.5'>
              <Film className='size-4' aria-hidden='true' />
              <span>{t('Video Generation')}</span>
            </TabsTrigger>
            <TabsTrigger value='image' className='gap-1.5'>
              <ImageIcon className='size-4' aria-hidden='true' />
              <span>{t('Image Generation')}</span>
            </TabsTrigger>
          </TabsList>

          <TabsContent value='video' className='space-y-6'>
            <Card>
              <CardHeader>
                <CardTitle className='text-lg'>
                  {t('Unified Video API (All Video Plugins)')}
                </CardTitle>
                <CardDescription>
                  {t(
                    'All enabled video plugins on this gateway (such as Seedance 2.5/2.6, Kling 4.5, HappyWan, Wan, Grok, and more) share the same asynchronous workflow: create a task, poll status, then download the MP4 video.'
                  )}
                </CardDescription>
              </CardHeader>
              <CardContent className='space-y-4'>
                <div className='grid gap-3 sm:grid-cols-3'>
                  <div className='border-border/60 rounded-lg border p-3'>
                    <Badge variant='secondary' className='mb-1.5 font-mono'>
                      1. POST
                    </Badge>
                    <p className='font-mono text-xs font-medium'>/v1/videos</p>
                    <p className='text-muted-foreground mt-1 text-xs'>
                      {t('Submit a task and receive task id')}
                    </p>
                  </div>
                  <div className='border-border/60 rounded-lg border p-3'>
                    <Badge variant='secondary' className='mb-1.5 font-mono'>
                      2. GET
                    </Badge>
                    <p className='font-mono text-xs font-medium'>
                      /v1/videos/{'{task_id}'}
                    </p>
                    <p className='text-muted-foreground mt-1 text-xs'>
                      {t('Poll status until completed or failed')}
                    </p>
                  </div>
                  <div className='border-border/60 rounded-lg border p-3'>
                    <Badge variant='secondary' className='mb-1.5 font-mono'>
                      3. GET
                    </Badge>
                    <p className='font-mono text-xs font-medium'>
                      /v1/videos/{'{task_id}'}/content
                    </p>
                    <p className='text-muted-foreground mt-1 text-xs'>
                      {t('Download the generated MP4 video')}
                    </p>
                  </div>
                </div>

                <Alert>
                  <Info className='size-4' aria-hidden='true' />
                  <AlertTitle>{t('Unified Parameter Notes')}</AlertTitle>
                  <AlertDescription>
                    {t(
                      'Use reference_images, reference_videos, or reference_audios with public HTTPS URLs for omni-reference models, and first_frame / last_frame for start/end-frame models. Supported durations, resolutions, audio toggles, and reference limits depend on the selected model.'
                    )}
                  </AlertDescription>
                </Alert>

                <div className='space-y-2'>
                  <h2 className='text-base font-semibold'>
                    {t('Request Parameters')}
                  </h2>
                  <ParamTable rows={VIDEO_CREATE_PARAMS} />
                </div>
              </CardContent>
            </Card>

            <CodeExampleCard
              title={t('Omni-Reference Video Generation Example')}
              method='POST'
              endpoint='/v1/videos'
              code={buildVideoCreateCurlExample(baseUrl)}
            />

            <CodeExampleCard
              title={t('First / Last Frame Video Example')}
              method='POST'
              endpoint='/v1/videos'
              code={buildVideoFramesCurlExample(baseUrl)}
            />

            <CodeExampleCard
              title={t('Poll Status & Download Video')}
              method='GET'
              endpoint='/v1/videos/{task_id}'
              code={buildVideoPollCurlExample(baseUrl)}
            />

            <CodeExampleCard
              title={t('Task Status & Response Example')}
              method='JSON'
              endpoint='/v1/videos/{task_id}'
              code={buildVideoResponseExample()}
            />
          </TabsContent>

          <TabsContent value='image' className='space-y-6'>
            <Card>
              <CardHeader>
                <CardTitle className='text-lg'>
                  {t('Unified Image API (Generation & Editing)')}
                </CardTitle>
                <CardDescription>
                  {t(
                    'All image models and plugins use the standard OpenAI Images endpoints. Use /v1/images/generations for text-to-image or URL references, and /v1/images/edits for image editing.'
                  )}
                </CardDescription>
              </CardHeader>
              <CardContent className='space-y-4'>
                <div className='grid gap-3 sm:grid-cols-2'>
                  <div className='border-border/60 rounded-lg border p-3'>
                    <Badge variant='secondary' className='mb-1.5 font-mono'>
                      POST
                    </Badge>
                    <p className='font-mono text-xs font-medium'>
                      /v1/images/generations
                    </p>
                    <p className='text-muted-foreground mt-1 text-xs'>
                      {t('Text-to-image and reference-based image generation')}
                    </p>
                  </div>
                  <div className='border-border/60 rounded-lg border p-3'>
                    <Badge variant='secondary' className='mb-1.5 font-mono'>
                      POST
                    </Badge>
                    <p className='font-mono text-xs font-medium'>
                      /v1/images/edits
                    </p>
                    <p className='text-muted-foreground mt-1 text-xs'>
                      {t(
                        'Image-to-image editing via multipart form upload or URL'
                      )}
                    </p>
                  </div>
                </div>

                <Alert>
                  <Info className='size-4' aria-hidden='true' />
                  <AlertTitle>{t('Image Plugin Notes')}</AlertTitle>
                  <AlertDescription>
                    {t(
                      'All custom image plugins on this gateway (such as Klong Image, GlobalStore, and Midjourney) use the standard OpenAI Images endpoints and return results synchronously. Pass Midjourney parameters such as --ar 16:9 directly in prompt, and use n=1 for Midjourney and async image models.'
                    )}
                  </AlertDescription>
                </Alert>

                <div className='space-y-2'>
                  <h2 className='text-base font-semibold'>
                    {t('Request Parameters')}
                  </h2>
                  <ParamTable rows={IMAGE_CREATE_PARAMS} />
                </div>
              </CardContent>
            </Card>

            <CodeExampleCard
              title={t('Universal Image Generation Example')}
              method='POST'
              endpoint='/v1/images/generations'
              code={buildImageGenerateCurlExample(baseUrl)}
            />

            <CodeExampleCard
              title={t('Reference & High-Resolution Image Example')}
              method='POST'
              endpoint='/v1/images/generations'
              code={buildImageReferenceCurlExample(baseUrl)}
            />

            <CodeExampleCard
              title={t('Universal Image Editing Example')}
              method='POST'
              endpoint='/v1/images/edits'
              code={buildImageEditCurlExample(baseUrl)}
            />
          </TabsContent>
        </Tabs>
      </main>
      <Footer />
    </PublicLayout>
  )
}
