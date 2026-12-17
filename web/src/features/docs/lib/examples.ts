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

export type ParamRow = {
  name: string
  type: string
  required: boolean
  descriptionKey: string
}

export const VIDEO_CREATE_PARAMS: ParamRow[] = [
  {
    name: 'model',
    type: 'string',
    required: true,
    descriptionKey:
      'Exact model ID enabled on this site (see Model Square or GET /v1/models), e.g. kling-4.5, seedance-2.5-official',
  },
  {
    name: 'prompt',
    type: 'string',
    required: true,
    descriptionKey:
      'Video generation prompt. When passing reference images, refer to them in order with @图1, @图2, etc.',
  },
  {
    name: 'duration / seconds',
    type: 'integer',
    required: false,
    descriptionKey:
      'Target video duration in seconds (for example 5, 10, 15, 30, 45). Supported range depends on the selected model.',
  },
  {
    name: 'resolution / size',
    type: 'string',
    required: false,
    descriptionKey:
      'Output resolution tier such as 480p, 720p, 1080p, 2k, 4k (or WxH). Supported tiers depend on the selected model.',
  },
  {
    name: 'aspect_ratio / ratio',
    type: 'string',
    required: false,
    descriptionKey:
      'Output aspect ratio such as 16:9, 9:16, 1:1, 4:3, 3:4, 21:9, or auto.',
  },
  {
    name: 'reference_images',
    type: 'string[]',
    required: false,
    descriptionKey:
      'Public HTTPS image URLs for reference-to-video generation. Keep the order aligned with prompt references.',
  },
  {
    name: 'reference_videos',
    type: 'string[]',
    required: false,
    descriptionKey:
      'Public HTTPS video URLs for models that support video references.',
  },
  {
    name: 'reference_audios',
    type: 'string[]',
    required: false,
    descriptionKey:
      'Public HTTPS audio URLs for models that support audio references.',
  },
]

export const IMAGE_CREATE_PARAMS: ParamRow[] = [
  {
    name: 'model',
    type: 'string',
    required: true,
    descriptionKey:
      'Exact image model ID enabled on this site (see Model Square or GET /v1/models).',
  },
  {
    name: 'prompt',
    type: 'string',
    required: true,
    descriptionKey: 'Text description of the image to generate or edit.',
  },
  {
    name: 'size',
    type: 'string',
    required: false,
    descriptionKey:
      'Output dimensions or resolution tier such as 1024x1024, 1K, 2K, or 4K (model dependent).',
  },
  {
    name: 'aspect_ratio',
    type: 'string',
    required: false,
    descriptionKey:
      'Aspect ratio such as 1:1, 16:9, 9:16, 4:3, or 3:4 (for models that accept aspect ratio).',
  },
  {
    name: 'n',
    type: 'integer',
    required: false,
    descriptionKey: 'Number of images to generate, defaults to 1.',
  },
  {
    name: 'quality',
    type: 'string',
    required: false,
    descriptionKey:
      'Quality tier such as standard, hd, or high (model dependent).',
  },
  {
    name: 'response_format',
    type: 'string',
    required: false,
    descriptionKey: 'Return format: url (default) or b64_json.',
  },
  {
    name: 'image / reference_images',
    type: 'string | string[]',
    required: false,
    descriptionKey:
      'Public HTTPS image URL(s) for image-to-image or reference editing; for multipart uploads use POST /v1/images/edits.',
  },
]

export function normalizeBaseUrl(origin: string): string {
  return origin.replace(/\/+$/, '') || 'https://your-gateway-domain.com'
}

export function buildModelsCurlExample(baseUrl: string): string {
  const root = normalizeBaseUrl(baseUrl)
  return `curl -X GET "${root}/v1/models" \\
  -H "Authorization: Bearer sk-your-api-key"`
}

export function buildVideoCreateCurlExample(baseUrl: string): string {
  const root = normalizeBaseUrl(baseUrl)
  return `curl -X POST "${root}/v1/videos" \\
  -H "Authorization: Bearer sk-your-api-key" \\
  -H "Content-Type: application/json" \\
  -d '{
    "model": "kling-4.5",
    "prompt": "@图1 一只小猫在窗边晒太阳，镜头缓慢推近",
    "duration": 5,
    "resolution": "1080p",
    "aspect_ratio": "16:9",
    "reference_images": [
      "https://example.com/cat.jpg"
    ]
  }'`
}

export function buildVideoPollCurlExample(baseUrl: string): string {
  const root = normalizeBaseUrl(baseUrl)
  return `# 1. 轮询任务状态（建议间隔 >= 5 秒）
curl -X GET "${root}/v1/videos/{task_id}" \\
  -H "Authorization: Bearer sk-your-api-key"

# 2. 任务完成后下载视频文件
curl -L -X GET "${root}/v1/videos/{task_id}/content" \\
  -H "Authorization: Bearer sk-your-api-key" \\
  -o output.mp4`
}

export function buildImageGenerateCurlExample(baseUrl: string): string {
  const root = normalizeBaseUrl(baseUrl)
  return `curl -X POST "${root}/v1/images/generations" \\
  -H "Authorization: Bearer sk-your-api-key" \\
  -H "Content-Type: application/json" \\
  -d '{
    "model": "gpt-image-1",
    "prompt": "清晨海边的一只橘猫，柔和自然光，电影级质感",
    "size": "1024x1024",
    "n": 1,
    "response_format": "url"
  }'`
}

export function buildImageEditCurlExample(baseUrl: string): string {
  const root = normalizeBaseUrl(baseUrl)
  return `curl -X POST "${root}/v1/images/edits" \\
  -H "Authorization: Bearer sk-your-api-key" \\
  -F "model=gpt-image-1" \\
  -F "prompt=将背景改为夕阳下的海滩，保持主体不变" \\
  -F "size=1024x1024" \\
  -F "image=@/path/to/source.png"`
}
