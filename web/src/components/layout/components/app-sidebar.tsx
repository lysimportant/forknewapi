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
import { AnimatePresence, motion, useReducedMotion } from 'motion/react'
import { lazy, Suspense, useRef, useState, type MouseEvent } from 'react'
import { useTranslation } from 'react-i18next'

import { Dialog } from '@/components/dialog'
import { LoadingState } from '@/components/loading-state'
import {
  Sidebar,
  SidebarContent,
  SidebarRail,
  useSidebar,
} from '@/components/ui/sidebar'
import { useLayout } from '@/context/layout-provider'
import { useSidebarView } from '@/hooks/use-sidebar-view'
import { useStatus } from '@/hooks/use-status'
import { MOTION_TRANSITION, MOTION_VARIANTS } from '@/lib/motion'

import { NavGroup } from './nav-group'
import { SidebarViewHeader } from './sidebar-view-header'

const CheckinCalendarCard = lazy(() =>
  import('@/features/profile/components/checkin-calendar-card').then(
    (module) => ({ default: module.CheckinCalendarCard })
  )
)

/**
 * Application sidebar.
 *
 * Adopts the Vercel / Cloudflare "drill-in" pattern: the URL drives
 * which sidebar *view* is rendered. Clicking a top-level entry like
 * `System Settings` swaps the sidebar to a contextual workspace —
 * with a `← Back to Dashboard` affordance — instead of stacking the
 * sub-navigation inside the root tree.
 *
 * Architecture:
 *   - View resolution + filtering: {@link useSidebarView}
 *   - View registry: `layout/lib/sidebar-view-registry.ts`
 *   - Per-view header: {@link SidebarViewHeader}
 *
 * Adding a new nested view only requires registering a {@link SidebarView}
 * in the registry; this component requires no changes.
 */
export function AppSidebar() {
  const { t } = useTranslation()
  const { collapsible, variant } = useLayout()
  const { isMobile, setOpenMobile } = useSidebar()
  const { key, view, navGroups } = useSidebarView()
  const { status } = useStatus()
  const shouldReduce = useReducedMotion()
  const [checkinOpen, setCheckinOpen] = useState(false)
  const returnFocus = useRef<HTMLButtonElement | null>(null)
  const checkinEnabled = status?.checkin_enabled === true

  function openCheckin(event: MouseEvent<HTMLButtonElement>) {
    returnFocus.current = isMobile
      ? document.querySelector<HTMLButtonElement>(
          '[data-slot="sidebar-trigger"]'
        )
      : event.currentTarget
    if (isMobile) setOpenMobile(false)
    setCheckinOpen(true)
  }

  return (
    <>
      <Sidebar collapsible={collapsible} variant={variant}>
        {view && <SidebarViewHeader view={view} />}

        <SidebarContent className='py-2'>
          <AnimatePresence mode='wait' initial={false}>
            <motion.div
              key={key}
              initial={
                shouldReduce ? false : MOTION_VARIANTS.sidebarSlide.initial
              }
              animate={MOTION_VARIANTS.sidebarSlide.animate}
              exit={
                shouldReduce ? undefined : MOTION_VARIANTS.sidebarSlide.exit
              }
              transition={MOTION_TRANSITION.fast}
              className='flex flex-col'
            >
              {navGroups.map((props) => (
                <NavGroup
                  key={props.id || props.title}
                  {...props}
                  checkinOpen={checkinOpen}
                  onCheckinOpen={openCheckin}
                />
              ))}
            </motion.div>
          </AnimatePresence>
        </SidebarContent>

        <SidebarRail />
      </Sidebar>
      <Dialog
        open={checkinOpen && checkinEnabled}
        onOpenChange={setCheckinOpen}
        onOpenChangeComplete={(open) => {
          if (open) return
          returnFocus.current?.focus()
          returnFocus.current = null
          setCheckinOpen(false)
        }}
        title={t('Daily Check-in')}
        headerClassName='sr-only'
        contentClassName='pt-11 sm:pt-11'
      >
        {checkinOpen && checkinEnabled && (
          <Suspense fallback={<LoadingState />}>
            <CheckinCalendarCard
              checkinEnabled={checkinEnabled}
              turnstileEnabled={Boolean(
                status?.turnstile_check && status?.turnstile_site_key
              )}
              turnstileSiteKey={status?.turnstile_site_key || ''}
            />
          </Suspense>
        )}
      </Dialog>
    </>
  )
}
