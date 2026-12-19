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
import { Card, CardContent, CardFooter, CardHeader } from '@/components/ui/card'
import { Skeleton } from '@/components/ui/skeleton'

import { VIEW_MODES, type ViewMode } from '../constants'

export interface LoadingSkeletonProps {
  viewMode?: ViewMode
}

export function LoadingSkeleton(props: LoadingSkeletonProps) {
  return (
    <div aria-busy='true'>
      <div className='mb-3 flex flex-col gap-2 pt-2 sm:mb-4 lg:flex-row lg:items-center lg:gap-3'>
        <Skeleton className='h-10 min-w-0 flex-1 rounded-lg' />
        <Skeleton className='h-10 w-full shrink-0 rounded-lg lg:w-[400px]' />
      </div>
      <div className='grid gap-3 xl:grid-cols-[196px_minmax(0,1fr)]'>
        <div className='hidden self-start rounded-xl border p-2.5 xl:block'>
          <Skeleton className='mb-3 h-5 w-20' />
          {Array.from({ length: 5 }, (_, index) => (
            <div
              key={index}
              className='flex flex-col gap-2 border-b py-3 last:border-0'
            >
              <Skeleton className='h-4 w-24' />
              <div className='flex flex-col gap-1'>
                <Skeleton className='h-7 w-full' />
                <Skeleton className='h-7 w-full' />
                <Skeleton className='h-7 w-full' />
              </div>
            </div>
          ))}
        </div>
        <div className='flex min-w-0 flex-col gap-3'>
          <div className='flex flex-wrap items-center justify-between gap-3 rounded-xl border p-3'>
            <Skeleton className='h-7 w-20' />
            <div className='flex flex-wrap gap-2'>
              <Skeleton className='h-7 w-32' />
              <Skeleton className='h-7 w-20' />
              <Skeleton className='h-7 w-24' />
            </div>
          </div>
          {props.viewMode === VIEW_MODES.TABLE ? (
            <div className='overflow-hidden rounded-xl border'>
              {Array.from({ length: 10 }, (_, index) => (
                <div
                  key={index}
                  className='flex gap-4 border-b p-4 last:border-0'
                >
                  <Skeleton className='h-5 w-40 max-w-full' />
                  <Skeleton className='h-5 flex-1' />
                  <Skeleton className='h-5 w-20' />
                </div>
              ))}
            </div>
          ) : (
            <div className='grid grid-cols-1 gap-2.5 sm:grid-cols-2 lg:grid-cols-3 xl:grid-cols-4 min-[1400px]:grid-cols-5'>
              {Array.from({ length: 10 }, (_, index) => (
                <Card key={index} size='sm' className='gap-2 py-2.5'>
                  <CardHeader className='flex flex-row gap-2 px-3'>
                    <Skeleton className='size-8 shrink-0 rounded-md' />
                    <div className='flex min-w-0 flex-1 flex-col gap-1.5'>
                      <Skeleton className='h-4 w-32 max-w-full' />
                      <Skeleton className='h-3 w-16' />
                    </div>
                    <Skeleton className='size-6 shrink-0' />
                  </CardHeader>
                  <CardContent className='flex flex-1 flex-col gap-2 px-3'>
                    <div className='flex flex-col gap-1.5'>
                      <Skeleton className='h-3 w-full' />
                      <Skeleton className='h-3 w-4/5' />
                    </div>
                    <div className='flex flex-col gap-1'>
                      <Skeleton className='h-3.5 w-14' />
                      <div className='grid grid-cols-2 gap-2'>
                        <Skeleton className='h-8' />
                        <Skeleton className='h-8' />
                      </div>
                    </div>
                    <div className='grid grid-cols-2 gap-2'>
                      <Skeleton className='h-3.5 w-20 max-w-full' />
                      <Skeleton className='h-3.5 w-20 max-w-full' />
                    </div>
                  </CardContent>
                  <CardFooter className='border-0 bg-transparent px-3 pt-0 pb-2.5'>
                    <div className='border-border/60 flex w-full items-center justify-between gap-1.5 border-t pt-1.5'>
                      <div className='flex items-start gap-2'>
                        <div className='flex w-[72px] shrink-0 flex-col gap-1'>
                          <Skeleton className='h-3 w-10' />
                          <div className='flex h-2.5 items-center gap-px'>
                            {Array.from({ length: 18 }, (_, bar) => (
                              <Skeleton
                                key={bar}
                                className='h-full w-[2px] rounded-xs'
                              />
                            ))}
                          </div>
                        </div>
                        <Skeleton className='h-6 w-6' />
                        <Skeleton className='h-6 w-7' />
                      </div>
                      <Skeleton className='h-6 w-10' />
                    </div>
                  </CardFooter>
                </Card>
              ))}
            </div>
          )}
        </div>
      </div>
    </div>
  )
}
