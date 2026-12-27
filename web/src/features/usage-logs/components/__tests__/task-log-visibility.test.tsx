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
import { getCoreRowModel, useReactTable } from '@tanstack/react-table'
import { render, screen, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { expect, it } from 'vitest'

import { DataTableView } from '@/components/data-table'

import type { TaskLog } from '../../types'
import { useTaskLogsColumns } from '../columns/task-logs-columns'
import { UsageLogsMobileList } from '../usage-logs-mobile-card'
import { UsageLogsProvider } from '../usage-logs-provider'

const taskLogs: [TaskLog] = [
  {
    id: 1,
    task_id: 'task_public',
    user_id: 7,
    channel_id: 3,
    platform: 'ailingg-video',
    action: 'unrecognized-action',
    group: 'default',
    quota: 100,
    submit_time: 1,
    status: 'FAILURE',
    progress: '60%',
    fail_reason: 'Generation was rejected',
    properties: {
      origin_model_name: 'requested-model',
      upstream_model_name: 'mapped-model',
    },
    admin_info: {
      task_plugin: {
        key: 'ailingg-video',
        name: '慧心AI视频',
        version: '1.0.0',
      },
    },
  },
]

function TaskLogsFixture(props: {
  admin: boolean
  mobile?: boolean
  logs?: TaskLog[]
}) {
  const columns = useTaskLogsColumns(props.admin, false)
  const table = useReactTable({
    data: props.logs ?? taskLogs,
    columns,
    getCoreRowModel: getCoreRowModel(),
  })

  if (props.mobile) {
    return <UsageLogsMobileList table={table} logCategory='task' />
  }
  return <DataTableView table={table} />
}

it.each(['desktop', 'mobile'])(
  'shows only the public task ID and public details in the %s self view',
  async (view) => {
    const user = userEvent.setup()
    render(<TaskLogsFixture admin={false} mobile={view === 'mobile'} />)

    expect(screen.getByText('task_public')).toBeVisible()
    expect(screen.queryByText('Plugin')).not.toBeInTheDocument()
    expect(
      screen.queryByText(/ailingg-video|慧心AI视频|Unknown/)
    ).not.toBeInTheDocument()

    await user.click(screen.getByRole('button', { name: 'View details' }))
    const details = within(await screen.findByRole('dialog'))

    for (const text of [
      'task_public',
      'Action',
      '60%',
      'Submit Time',
      'requested-model',
      'Generation was rejected',
    ]) {
      expect(details.getByText(text)).toBeVisible()
    }
    expect(
      details.queryByText(
        /Platform|Actual Model|Task Plugin|Admin Only|ailingg-video|慧心AI视频|mapped-model/
      )
    ).not.toBeInTheDocument()
  }
)

it('shows plugin and platform details to administrators', async () => {
  const user = userEvent.setup()
  render(
    <UsageLogsProvider>
      <TaskLogsFixture admin />
    </UsageLogsProvider>
  )

  expect(screen.getByRole('columnheader', { name: 'Plugin' })).toBeVisible()
  expect(screen.getByText('ailingg-video · Unknown')).toBeVisible()
  expect(screen.getByText('慧心AI视频')).toBeVisible()
  expect(screen.getByText('ailingg-video @ 1.0.0')).toBeVisible()

  await user.click(screen.getByRole('button', { name: 'View details' }))
  const details = within(await screen.findByRole('dialog'))

  for (const text of [
    'Admin Only',
    'Platform',
    'Actual Model',
    'mapped-model',
    'Task Plugin',
    '慧心AI视频',
  ]) {
    expect(details.getByText(text)).toBeVisible()
  }
})

const refundNotice = '原扣298积分已退还'
const missingVideoReason = '视频生成失败，暂未收到具体原因'

it.each([
  { view: 'desktop self', admin: false, mobile: false },
  { view: 'mobile self', admin: false, mobile: true },
  { view: 'desktop admin', admin: true, mobile: false },
  { view: 'mobile admin', admin: true, mobile: true },
])(
  'shows the failure reason without the refund notice in the $view log',
  async ({ admin, mobile }) => {
    const user = userEvent.setup()
    const logs = [
      { ...taskLogs[0], fail_reason: `${missingVideoReason}，${refundNotice}` },
    ]
    render(
      <UsageLogsProvider>
        <TaskLogsFixture admin={admin} mobile={mobile} logs={logs} />
      </UsageLogsProvider>
    )

    expect(screen.getByText(missingVideoReason)).toBeVisible()
    expect(screen.queryByText(refundNotice, { exact: false })).toBeNull()

    await user.click(screen.getByRole('button', { name: 'View details' }))
    const details = within(await screen.findByRole('dialog'))
    expect(details.getByText(missingVideoReason)).toBeVisible()
    expect(details.queryByText(refundNotice, { exact: false })).toBeNull()
  }
)

const upstreamVideoReason =
  '分辨率必须小于 1080p，时长必须为 5 秒，内容审核未通过'

it.each([
  {
    description: 'a prefixed structured upstream error',
    failReason: `fail_to_fetch_task: ${JSON.stringify({
      error: { message: `${upstreamVideoReason}。${refundNotice}` },
    })}`,
    expected: upstreamVideoReason,
  },
  {
    description: 'a refund-only failure reason',
    failReason: refundNotice,
    expected: 'Task failed',
  },
])(
  'shows a readable reason for $description in the list and details',
  async ({ failReason, expected }) => {
    const user = userEvent.setup()
    const logs = [{ ...taskLogs[0], fail_reason: failReason }]
    render(<TaskLogsFixture admin={false} logs={logs} />)

    expect(screen.getByText(expected)).toBeVisible()
    expect(
      screen.queryByText(/fail_to_fetch_task|原扣298积分已退还/)
    ).toBeNull()

    await user.click(screen.getByRole('button', { name: 'View details' }))
    const details = within(await screen.findByRole('dialog'))
    expect(details.getByText(expected)).toBeVisible()
    expect(
      details.queryByText(/fail_to_fetch_task|原扣298积分已退还/)
    ).toBeNull()
  }
)

it('omits Quota from failed admin details but keeps the submission review action', async () => {
  const user = userEvent.setup()
  const logs = [
    {
      ...taskLogs[0],
      admin_info: {
        ...taskLogs[0].admin_info,
        submission_status: 'needs_review',
      },
    },
  ]
  render(
    <UsageLogsProvider>
      <TaskLogsFixture admin logs={logs} />
    </UsageLogsProvider>
  )

  expect(screen.getByText('待核查')).toBeVisible()
  await user.click(screen.getByRole('button', { name: 'View details' }))
  const details = within(await screen.findByRole('dialog'))

  expect(details.getByText('待核查（未自动退款）')).toBeVisible()
  expect(
    details.getByRole('button', { name: '确认上游未扣费并退款' })
  ).toBeEnabled()
  expect(details.queryByText('Quota')).toBeNull()
})

it('keeps Quota in successful admin details', async () => {
  const user = userEvent.setup()
  const logs = [{ ...taskLogs[0], status: 'SUCCESS', fail_reason: undefined }]
  render(
    <UsageLogsProvider>
      <TaskLogsFixture admin logs={logs} />
    </UsageLogsProvider>
  )

  await user.click(screen.getByRole('button', { name: 'View details' }))
  const details = within(await screen.findByRole('dialog'))
  expect(details.getByText('Quota')).toBeVisible()
})
