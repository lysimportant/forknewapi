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
import { createFileRoute, notFound } from '@tanstack/react-router'

import { StudioPage } from '@/features/studio'
import { isStudioTool } from '@/features/studio/tools'

export const Route = createFileRoute('/_authenticated/studio/$tool')({
  beforeLoad: ({ params }) => {
    if (!isStudioTool(params.tool)) throw notFound()
    return { studioTool: params.tool }
  },
  component: StudioRoute,
})

function StudioRoute() {
  const tool = Route.useRouteContext({
    select: (context) => context.studioTool,
  })
  return <StudioPage tool={tool} />
}
