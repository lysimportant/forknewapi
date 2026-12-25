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
import { MANJU_CANVAS_URL } from '@/lib/constants'

export const STUDIO_AUTHORIZE_PATH = '/api/canvas/authorize'
const CALLBACK_URL = new URL('/v1/auth/newapi/callback', MANJU_CANVAS_URL)

export function readStudioAuthorization(receipt: Document, url: URL) {
  if (
    receipt.scripts.length > 0 ||
    url.username ||
    url.password ||
    url.hash ||
    url.searchParams.has('prompt')
  ) {
    return null
  }

  const redirects = url.searchParams.getAll('redirect_uri')
  const states = url.searchParams.getAll('state')
  const state = states[0]
  const requestToken = receipt
    .querySelector('#canvas-embedded-authorization')
    ?.getAttribute('data-request-token')
  if (
    redirects.length !== 1 ||
    redirects[0] !== CALLBACK_URL.href ||
    states.length !== 1 ||
    !state?.trim() ||
    !requestToken?.trim()
  ) {
    return null
  }

  return { receipt, receiptURL: receipt.URL, state, requestToken }
}

export function readStudioCallback(redirect: unknown, expectedState: string) {
  if (typeof redirect !== 'string') return null

  const url = new URL(redirect)
  const states = url.searchParams.getAll('state')
  const codes = url.searchParams.getAll('code')
  if (
    url.origin !== CALLBACK_URL.origin ||
    url.pathname !== CALLBACK_URL.pathname ||
    url.username ||
    url.password ||
    url.hash ||
    url.searchParams.size !== 2 ||
    states.length !== 1 ||
    states[0] !== expectedState ||
    codes.length !== 1 ||
    !codes[0]?.trim()
  ) {
    return null
  }

  return url.href
}
