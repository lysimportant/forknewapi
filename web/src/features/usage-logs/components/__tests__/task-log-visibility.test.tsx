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

const taskLogs: TaskLog[] = [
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

function TaskLogsFixture(props: { admin: boolean; mobile?: boolean }) {
  const columns = useTaskLogsColumns(props.admin, false)
  const table = useReactTable({
    data: taskLogs,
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
