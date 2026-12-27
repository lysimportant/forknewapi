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
import assert from 'node:assert/strict'

import { describe, expect, test } from 'vitest'

import {
  formatTaskFailureReason,
  resolveTaskDetailAccess,
} from '../lib/task-details'
import type { TaskLog } from '../types'

const task: TaskLog = {
  id: 1,
  user_id: 7,
  platform: 'document-parser',
  task_id: 'task_public',
  action: 'GENERATE',
  channel_id: 3,
  group: 'default',
  quota: 100,
  submit_time: 1,
  status: 'SUCCESS',
  admin_info: {
    task_plugin: {
      key: 'document-parser',
      name: 'Document Parser',
      version: '1.2.3',
      author: {
        name: 'Community Maintainer',
        url: 'https://plugins.example.com/maintainers/community',
      },
    },
  },
  root_info: {
    task_plugin: {
      key: 'document-parser',
      version: '1.2.3',
      api_version: 1,
      generation: 42,
    },
    upstream_task_id: 'upstream-private',
    node_name: 'node-a',
  },
}

describe('task detail access', () => {
  test('does not expose elevated fields in a self view', () => {
    assert.deepEqual(resolveTaskDetailAccess(task, false, false), {})
  })

  test('gives admins plugin identity without root diagnostics', () => {
    assert.deepEqual(resolveTaskDetailAccess(task, true, false), {
      plugin: task.admin_info?.task_plugin,
    })
  })

  test('adds runtime and upstream diagnostics for root', () => {
    assert.deepEqual(resolveTaskDetailAccess(task, true, true), {
      plugin: task.admin_info?.task_plugin,
      runtime: task.root_info?.task_plugin,
      upstreamTaskId: 'upstream-private',
      nodeName: 'node-a',
    })
  })
})

describe('task failure reason', () => {
  test.each([undefined, null, '', ' \n '])(
    'returns empty text for %j',
    (raw) => {
      expect(formatTaskFailureReason(raw)).toBe('')
    }
  )

  test('returns empty text for unexpected non-string input', () => {
    expect(formatTaskFailureReason(298 as unknown as string)).toBe('')
  })

  test.each([
    '上游返回 429：1080p 视频时长必须为 5 秒。',
    'Insufficient credits for the requested duration.',
    'Content filter rejected the prompt (HTTP 400).',
    '扣除积分失败，系统无法核对任务账户 429。',
  ])('keeps a plain diagnostic unchanged: %s', (raw) => {
    expect(formatTaskFailureReason(raw)).toBe(raw)
  })

  test.each([
    [
      '视频生成失败，暂未收到具体原因，原扣298积分已退还',
      '视频生成失败，暂未收到具体原因',
    ],
    [
      '生成结果未通过内容审核，请调整提示词或素材后重试；本站原扣积分已退回',
      '生成结果未通过内容审核，请调整提示词或素材后重试',
    ],
    ['上游已扣费：298 积分。分辨率必须小于 1080p', '分辨率必须小于 1080p'],
    [
      '视频生成失败（ 原扣 298 积分已退还 ）\n时长必须为 5 秒',
      '视频生成失败\n时长必须为 5 秒',
    ],
    [
      '内容审核未通过；已退款 298.5 积分；请调整素材',
      '内容审核未通过；请调整素材',
    ],
    [
      'Video generation failed. 298.5 credits were refunded. Try a shorter video.',
      'Video generation failed. Try a shorter video.',
    ],
    [
      'Upstream charged 298 credits. Invalid aspect ratio.',
      'Invalid aspect ratio.',
    ],
    ['失败 原扣298积分已退还', '失败'],
    ['失败，本次扣除298积分已退回', '失败'],
    ['失败，原扣298积分已退还到账户', '失败'],
    ['失败，扣除 298 积分，已返还', '失败'],
    ['失败，原扣298积分已退还 (request id: abc)', '失败 (request id: abc)'],
    [
      '输出仅支持 720p，积分已原路退回；素材时长至少 5 秒',
      '输出仅支持 720p，素材时长至少 5 秒',
    ],
  ])('removes the billing notice from %s', (raw, expected) => {
    expect(formatTaskFailureReason(raw)).toBe(expected)
  })

  test.each([
    ['视频生成失败，余额不足，剩余298积分', '视频生成失败，余额不足'],
    [
      '[429] The account needs 298 credits to continue.',
      '[429] The account needs credits to continue.',
    ],
    [
      '余额不足，生成 1080p 视频需要 500 积分，已提交 3 次',
      '余额不足，生成 1080p 视频需要积分，已提交 3 次',
    ],
    ['余额不足（剩余额度：298），请求编号 429', '余额不足，请求编号 429'],
  ])(
    'hides the amount while keeping the diagnostic from %s',
    (raw, expected) => {
      expect(formatTaskFailureReason(raw)).toBe(expected)
    }
  )

  test.each([
    [
      JSON.stringify({ error: { message: 'Invalid aspect ratio' } }),
      'Invalid aspect ratio',
    ],
    [
      JSON.stringify({
        message: '视频生成失败。原扣298积分已退还',
        credits: 298,
      }),
      '视频生成失败',
    ],
    [
      `fail_to_fetch_task: ${JSON.stringify({ error: { message: '1080p is unsupported for 5 seconds. Refunded 298 credits.' } })}`,
      '1080p is unsupported for 5 seconds',
    ],
    [JSON.stringify({ data: { fail_reason: '音频时长超限' } }), '音频时长超限'],
  ])('returns the readable message from %s', (raw, expected) => {
    expect(formatTaskFailureReason(raw)).toBe(expected)
  })

  test.each([
    '（原扣298积分已退还）',
    'Refund: 298 credits.',
    '298 积分',
    '积分已退还',
    '已返还298积分',
    '积分已原路退回',
    '已退还积分',
    '额度已退还',
    '退回积分298',
    '已返还至账户',
    '已退回您的账户',
    '[298]',
    'fail_to_fetch_task: {"error":{"message":"扣费 298 积分"',
    '{"quota":298,"error":{"code":429}}',
    '{"message":"Refunded 298 credits"}',
  ])(
    'returns the translated fallback key when %s contains no diagnosis',
    (raw) => {
      expect(formatTaskFailureReason(raw)).toBe('Task failed')
    }
  )
})
