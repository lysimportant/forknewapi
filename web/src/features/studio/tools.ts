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
export const STUDIO_TOOLS = {
  canvas: { title: 'Manju Canvas', next: '/?embed=1' },
  image: { title: 'Image Studio', next: '/studio?view=image&embed=1' },
  video: { title: 'Video Studio', next: '/studio?view=video&embed=1' },
} as const

export type StudioTool = keyof typeof STUDIO_TOOLS
export type StudioPath = (typeof STUDIO_TOOLS)[StudioTool]['next']

export function isStudioTool(tool: string): tool is StudioTool {
  return Object.hasOwn(STUDIO_TOOLS, tool)
}
