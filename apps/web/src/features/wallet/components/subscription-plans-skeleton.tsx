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
import { Card, CardContent, CardHeader } from '@/components/ui/card'
import { Skeleton } from '@/components/ui/skeleton'

// ---------------------------------------------------------------------------
// Loading placeholder
// ---------------------------------------------------------------------------
//
// Mirrors the loaded card's header + plan grid so the panel does not jump when
// the parallel plan/subscription requests resolve.

const SKELETON_PLAN_KEYS = ['first', 'second', 'third']

export function SubscriptionPlansSkeleton() {
  return (
    <Card data-card-hover='false' className='gap-0 overflow-hidden py-0'>
      <CardHeader className='border-b p-3 !pb-3 sm:p-5 sm:!pb-5'>
        <Skeleton className='h-6 w-32' />
      </CardHeader>
      <CardContent className='space-y-4 p-3 sm:p-5'>
        <Skeleton className='h-20 w-full' />
        <div className='grid grid-cols-1 gap-4 sm:grid-cols-2 xl:grid-cols-3'>
          {SKELETON_PLAN_KEYS.map((key) => (
            <Skeleton key={key} className='h-48 w-full' />
          ))}
        </div>
      </CardContent>
    </Card>
  )
}