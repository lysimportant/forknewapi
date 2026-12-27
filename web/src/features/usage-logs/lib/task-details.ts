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
import type { TaskLog, TaskPluginInfo, TaskPluginRuntimeInfo } from '../types'

const taskFetchErrorPrefix = /^fail_to_fetch_task\b\s*[:：]?\s*/i
const structuredFailure = /^(?:\{|\[\s*(?:[{["\]]|$))/

const amount = String.raw`[+-]?\d+(?:[,，]\d{3})*(?:[.．]\d+)?`
const chineseCreditUnit = '(?:积分|積分|点数|點數|额度|額度)'
const chineseUnit = `(?:${chineseCreditUnit}|元)`
const chineseQuantity = String.raw`(?:${amount}\s*${chineseUnit}|${chineseUnit}(?:\s*${amount})?)`
const refund = String.raw`(?:原路\s*)?(?:退[还還回]|退款|返[还還])`
const refundAccount = String.raw`(?:[到至]\s*)?(?:您的\s*)?[账帳賬][户戶]`
const refundStatus = String.raw`(?:已|未)\s*${refund}(?:\s*${refundAccount})?`
const chargedAmount = String.raw`[费費](?:\s*金[额額])?(?:(?:\s*[:：])?\s*${amount}\s*${chineseUnit}?)?`
const chineseNotices = [
  String.raw`(?:原\s*)?(?:(?:已|未)\s*)?扣\s*(?:${chargedAmount}|(?:除\s*)?${chineseQuantity})(?:\s*${refundStatus})?`,
  String.raw`(?:(?:已|未)\s*)?${refund}(?:\s*[:：])?\s*(?:${chineseQuantity}|${amount})(?:\s*${refundAccount})?`,
  String.raw`${chineseQuantity}\s*${refundStatus}`,
  String.raw`${amount}\s*${chineseUnit}`,
  String.raw`(?:剩[余餘]|可用)\s*${amount}\s*${chineseUnit}`,
  String.raw`(?:[余餘][额額]|(?:剩[余餘]|可用)\s*${chineseCreditUnit})(?:\s*[:：])?\s*${amount}(?:\s*${chineseUnit})?`,
  refundStatus,
].join('|')
const chineseNotice = String.raw`(?:(?:本站|平台|上游|本次)\s*)?(?:${chineseNotices})`
const englishCredits = String.raw`${amount}\s+credits?\b`
const englishNotices = [
  String.raw`(?:upstream\s+)?(?:charge[ds]?|deducted|refund(?:ed)?)(?:\s*:)?\s*${englishCredits}`,
  String.raw`${englishCredits}(?:\s+(?:(?:were|was|have been|has been)\s+)?(?:charged|deducted|refunded|remaining|available)\b)?`,
  String.raw`(?:remaining|available)\s+credits?\s*:\s*${amount}`,
].join('|')
const billingNotice = `(?:${chineseNotice}|${englishNotices})`
const punctuation = '，。；：、！？,.;:!?'
const separator = String.raw`[\s${punctuation}]`
const clauseBreak = String.raw`[\r\n${punctuation}]`
const requestIdMarker = String.raw`[（(\[]\s*(?:request[ _-]*id|请求(?:编号|号|ID))\s*[:：]`
const requestIdStart = new RegExp(`^${requestIdMarker}`, 'i')
const billingBoundary = String.raw`(?=[ \t]*(?:$|${clauseBreak}|${requestIdMarker}))`
const leadingSeparators = new RegExp(`^${separator}+`)
const billingClause = [
  String.raw`[（(\[]\s*${billingNotice}\s*[）)\]]`,
  String.raw`(?<=^|${clauseBreak})([ \t]*)${billingNotice}${billingBoundary}`,
  String.raw`(?<=[ \t])(?=原\s*扣|本次\s*扣)${chineseNotice}${billingBoundary}`,
].join('|')
const billingClauses = new RegExp(
  String.raw`(?<!${separator})(${separator}*)(?:${billingClause})`,
  'i'
)
const creditAmountStart = String.raw`(?<![\w+-])(?<!\d[.,，．])`
const embeddedChineseAmount = new RegExp(
  String.raw`(?:(?<=\p{Script=Han})[ \t]+)?${creditAmountStart}${amount}[ \t]*(?=${chineseCreditUnit})`,
  'gu'
)
const embeddedEnglishAmount = new RegExp(
  String.raw`${creditAmountStart}${amount}[ \t]+(?=credits?\b)`,
  'gi'
)

function stripTaskBillingNotices(message: string): string {
  const [first, ...parts] = message.split(billingClauses)
  let formatted = first
  let separatorBeforeNotice: string | undefined

  // Adjacent notices retain the first separator until the next diagnostic.
  for (let index = 0; index < parts.length; index += 3) {
    separatorBeforeNotice ??= parts[index] + (parts[index + 1] ?? '')
    const after = parts[index + 2]
    const diagnosis = after.replace(leadingSeparators, '')
    if (!diagnosis) continue

    const separatorAfterNotice = after.slice(0, after.length - diagnosis.length)
    if (formatted) {
      if (requestIdStart.test(diagnosis)) {
        formatted += separatorAfterNotice || ' '
      } else {
        formatted += separatorBeforeNotice.trim()
          ? separatorBeforeNotice
          : separatorAfterNotice || separatorBeforeNotice
      }
    }
    formatted += diagnosis
    separatorBeforeNotice = undefined
  }
  return formatted
}

function failureMessageFields(value: unknown): unknown[] {
  if (!value || typeof value !== 'object') return []
  const record = value as Record<string, unknown>
  return [
    record.fail_reason,
    record.failReason,
    record.error_message,
    record.errorMessage,
    record.reason,
    record.detail,
    record.message,
    record.msg,
    record.status_msg,
  ]
}

function structuredFailureMessages(input: string): unknown[] | undefined {
  if (!input.startsWith('{') && !input.startsWith('[')) return undefined
  try {
    const value: unknown = JSON.parse(input)
    if (!value || typeof value !== 'object') return []
    const payload = value as Record<string, unknown>
    const data = payload.data as Record<string, unknown> | null | undefined
    return [
      payload.error,
      ...failureMessageFields(payload.error),
      data?.error,
      ...failureMessageFields(data?.error),
      ...failureMessageFields(data),
      ...failureMessageFields(payload.output),
      ...failureMessageFields(payload.base_resp),
      ...failureMessageFields(payload),
    ]
  } catch {
    return structuredFailure.test(input) ? [] : undefined
  }
}

/** Format historical upstream task errors for display without billing notices. */
export function formatTaskFailureReason(raw?: string | null): string {
  if (typeof raw !== 'string') return ''
  const input = raw.trim()
  if (!input) return ''

  const unwrapped = input.replace(taskFetchErrorPrefix, '')
  const structured = structuredFailureMessages(unwrapped)
  const candidates = structured ?? [unwrapped === input ? raw : unwrapped]

  for (const candidate of candidates) {
    if (typeof candidate !== 'string') continue
    const message = candidate.trim()
    if (!message || (structured && message === 'success')) continue
    if (structured && structuredFailureMessages(message) !== undefined) continue
    const formatted = stripTaskBillingNotices(candidate)
      .replace(embeddedChineseAmount, '')
      .replace(embeddedEnglishAmount, '')
    if (formatted.trim()) return structured ? formatted.trim() : formatted
  }
  return 'Task failed'
}

export interface TaskDetailAccess {
  plugin?: TaskPluginInfo
  runtime?: TaskPluginRuntimeInfo
  upstreamTaskId?: string
  nodeName?: string
}

export function resolveTaskDetailAccess(
  log: TaskLog,
  isAdmin: boolean,
  isRoot: boolean
): TaskDetailAccess {
  if (!isAdmin) return {}

  const access: TaskDetailAccess = {
    plugin: log.admin_info?.task_plugin,
  }
  if (!isRoot) return access

  access.runtime = log.root_info?.task_plugin
  access.upstreamTaskId = log.root_info?.upstream_task_id
  access.nodeName = log.root_info?.node_name
  return access
}
