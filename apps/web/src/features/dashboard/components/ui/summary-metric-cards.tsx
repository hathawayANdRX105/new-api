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
import {
  CardStaggerContainer,
  CardStaggerItem,
} from '@/components/page-transition'
import type { SummaryMetricItem } from '@/features/dashboard/hooks/use-summary-metrics'
import { cn } from '@/lib/utils'

import { StatCard } from './stat-card'

type SummaryMetricCardsProps = {
  items: SummaryMetricItem[]
  loading?: boolean
  className?: string
}

/**
 * Renders the overview metrics as one row of three panels. It carries no
 * outer card so callers decide the surrounding surface.
 */
export function SummaryMetricCards({
  items,
  loading,
  className,
}: SummaryMetricCardsProps) {
  return (
    <CardStaggerContainer
      className={cn('grid grid-cols-3 gap-1.5 sm:gap-3', className)}
    >
      {items.map((item) => (
        <CardStaggerItem
          key={item.key}
          className='bg-muted/60 rounded-lg border px-2 py-1.5 sm:rounded-xl sm:p-3'
        >
          <StatCard
            title={item.title}
            value={item.value}
            description={item.description}
            icon={item.icon}
            tone={item.tone}
            sparkline={item.sparkline}
            sparklineVariant='line'
            loading={loading}
            compactMobile
          />
        </CardStaggerItem>
      ))}
    </CardStaggerContainer>
  )
}
