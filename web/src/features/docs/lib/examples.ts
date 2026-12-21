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
      'Exact model ID enabled on this site (see Model Square or GET /v1/models), e.g. seedance-2.6-line1-full, kling-4.5-1080p, happywan-prime.',
  },
  {
    name: 'prompt',
    type: 'string',
    required: true,
    descriptionKey:
      'Video generation prompt. When passing reference media, refer to them in order such as @图1, @视频1, or @音频1 (model dependent).',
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
      'Output resolution tier such as 480p, 720p, 1080p, 2k, 4k (or WxH like 1920x1080). Do not pass both size and resolution together; supported tiers depend on the model.',
  },
  {
    name: 'aspect_ratio / ratio',
    type: 'string',
    required: false,
    descriptionKey:
      'Output aspect ratio such as 16:9, 9:16, 1:1, 4:3, 3:4, 21:9, auto, or adaptive.',
  },
  {
    name: 'first_frame / last_frame',
    type: 'string',
    required: false,
    descriptionKey:
      'Public HTTPS image URL for first-frame / last-frame generation on supported models (such as kling-4.5-1080p, happywan-prime). Omni-reference-only models reject frame fields and require reference_images.',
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
  {
    name: 'generate_audio',
    type: 'boolean',
    required: false,
    descriptionKey:
      'Whether to generate synchronized audio (true or false) on models that support audio output (such as Seedance 2.5/2.6 and HappyWan).',
  },
  {
    name: 'seed',
    type: 'integer',
    required: false,
    descriptionKey:
      'Optional random seed for reproducible results on models that support seeding.',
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
    name: 'size / resolution',
    type: 'string',
    required: false,
    descriptionKey:
      'Output dimensions (e.g. 1024x1024) or resolution tier (1K, 2K, 4K, 8K depending on model). Do not pass both size and resolution together.',
  },
  {
    name: 'aspect_ratio / ratio',
    type: 'string',
    required: false,
    descriptionKey:
      'Aspect ratio such as 1:1, 16:9, 9:16, 4:3, 3:4, or 21:9 (for models that accept aspect ratio).',
  },
  {
    name: 'n',
    type: 'integer',
    required: false,
    descriptionKey:
      'Number of images to generate, defaults to 1. Midjourney and some async image plugins only support n=1.',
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
    descriptionKey:
      'Return format: url (default) or b64_json. Some custom image plugins only return url.',
  },
  {
    name: 'image / reference_images',
    type: 'string | string[]',
    required: false,
    descriptionKey:
      'Public HTTPS image URL(s) for image-to-image or reference editing; for multipart uploads use POST /v1/images/edits.',
  },
  {
    name: 'task_id / index / action',
    type: 'string / integer',
    required: false,
    descriptionKey:
      'Midjourney follow-up action parameters on midjourney-image channels: origin task_id, image index (1-4), and action (UPSCALE or VARIATION).',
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
    "model": "seedance-2.6-line1-full",
    "prompt": "@图1 中的角色参考 @视频1 的动作节奏，搭配 @音频1 的环境氛围，镜头缓慢推近",
    "duration": 10,
    "resolution": "1080p",
    "aspect_ratio": "16:9",
    "generate_audio": true,
    "reference_images": [
      "https://example.com/character.jpg"
    ],
    "reference_videos": [
      "https://example.com/motion.mp4"
    ],
    "reference_audios": [
      "https://example.com/bgm.mp3"
    ]
  }'`
}

export function buildVideoFramesCurlExample(baseUrl: string): string {
  const root = normalizeBaseUrl(baseUrl)
  return `curl -X POST "${root}/v1/videos" \\
  -H "Authorization: Bearer sk-your-api-key" \\
  -H "Content-Type: application/json" \\
  -d '{
    "model": "kling-4.5-1080p",
    "prompt": "镜头从首帧清晨窗景平滑过渡到尾帧黄昏室内，光影自然流转",
    "duration": 5,
    "resolution": "1080p",
    "aspect_ratio": "16:9",
    "first_frame": "https://example.com/first.jpg",
    "last_frame": "https://example.com/last.jpg"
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

export function buildVideoResponseExample(): string {
  return `// status 状态流转: queued -> in_progress -> completed | failed
// 任务完成后请通过 GET /v1/videos/{task_id}/content 下载 MP4，响应体不直接暴露上游地址

// 已完成 (status: "completed")
{
  "id": "task_01JXYZ...",
  "object": "video",
  "model": "seedance-2.6-line1-full",
  "status": "completed",
  "progress": 100,
  "created_at": 1766200000,
  "completed_at": 1766200120,
  "seconds": "10"
}

// 失败 (status: "failed")
{
  "id": "task_01JXYZ...",
  "object": "video",
  "model": "seedance-2.6-line1-full",
  "status": "failed",
  "progress": 100,
  "created_at": 1766200000,
  "error": {
    "code": "video_generation_failed",
    "message": "Upstream video generation failed"
  }
}`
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

export function buildImageReferenceCurlExample(baseUrl: string): string {
  const root = normalizeBaseUrl(baseUrl)
  return `# 高清参考图出图（Klong Image / GlobalStore 等支持 1K/2K/4K）
# 若使用 Midjourney 渠道，可在 prompt 末尾追加参数，如: --ar 16:9 --s 100
curl -X POST "${root}/v1/images/generations" \\
  -H "Authorization: Bearer sk-your-api-key" \\
  -H "Content-Type: application/json" \\
  -d '{
    "model": "bananapro",
    "prompt": "保持参考图角色形象一致，更换为晚霞海边背景，电影光影",
    "resolution": "2K",
    "aspect_ratio": "16:9",
    "n": 1,
    "reference_images": [
      "https://example.com/character.png"
    ]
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
