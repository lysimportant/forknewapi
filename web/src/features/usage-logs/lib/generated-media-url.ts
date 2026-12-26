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
import type { GeneratedMediaItem } from '../types'

const privateLogImagePath = /^\/api\/log\/media\/[0-9a-f]{32}$/
const privateLogImagePathLength = '/api/log/media/'.length + 32
const authGatedVideoProxy = /\/v1\/videos\/[^/]+\/content(?:[?#]|$)/i

export function isPrivateLogImage(item: GeneratedMediaItem): boolean {
  return (
    item.type === 'image' &&
    typeof item.url === 'string' &&
    item.url.length === privateLogImagePathLength &&
    privateLogImagePath.test(item.url)
  )
}

export function isSafeHttpUrl(raw: string): boolean {
  return /^https?:\/\/\S+$/i.test(raw.trim())
}

export function isPreviewableLogMedia(item: GeneratedMediaItem): boolean {
  return (
    item != null &&
    typeof item.url === 'string' &&
    (isPrivateLogImage(item) ||
      (isSafeHttpUrl(item.url) && !authGatedVideoProxy.test(item.url.trim())))
  )
}
