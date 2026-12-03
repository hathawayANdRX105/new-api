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
import { useQuery } from '@tanstack/react-query'
import type { LucideIcon } from 'lucide-react'
import { useMemo } from 'react'

import { getUserQuotaDates } from '@/features/dashboard/api'
import { useSummaryCardsConfig } from '@/features/dashboard/hooks/use-dashboard-config'
import type { QuotaDataItem } from '@/features/dashboard/types'
import { useStatus } from '@/hooks/use-status'
import { getCurrencyLabel, isCurrencyDisplayEnabled } from '@/lib/currency'
import { formatNumber, formatQuota } from '@/lib/format'
import { computeTimeRange } from '@/lib/time'
import { useAuthStore } from '@/stores/auth-store'

const SUMMARY_SPARKLINE_BUCKETS = 12
const EMPTY_USAGE_TREND: QuotaDataItem[] = []

type SummarySparklineKey = 'usage' | 'requests'

type SummaryMetricTone = 'accent-1' | 'accent-2' | 'accent-3'

const SUMMARY_METRIC_TONES: SummaryMetricTone[] = [
  'accent-1',
  'accent-2',
  'accent-3',
]

export interface SummaryMetricItem {
  key: string
  title: string
  value: string
  description: string
  icon: LucideIcon
  tone: SummaryMetricTone
  sparkline?: number[]
}

export interface SummaryUsageMetrics {
  remainQuota: number
  recentUsage: number
  runwayDays: number | null
}

export interface SummaryMetrics {
  items: SummaryMetricItem[]
  loading: boolean
  usage: SummaryUsageMetrics
}

function getBucketIndex(
  timestamp: number,
  start: number,
  end: number,
  bucketCount: number
): number {
  if (end <= start) return 0
  const ratio = (timestamp - start) / (end - start)
  return Math.min(bucketCount - 1, Math.max(0, Math.floor(ratio * bucketCount)))
}

function buildSummarySparklines(
  data: QuotaDataItem[],
  start: number,
  end: number
): Record<SummarySparklineKey, number[]> {
  const usage = Array.from({ length: SUMMARY_SPARKLINE_BUCKETS }, () => 0)
  const requests = Array.from({ length: SUMMARY_SPARKLINE_BUCKETS }, () => 0)

  for (const item of data) {
    const timestamp = Number(item.created_at) || start
    const index = getBucketIndex(
      timestamp,
      start,
      end,
      SUMMARY_SPARKLINE_BUCKETS
    )
    usage[index] += Number(item.quota_display) || 0
    requests[index] += Number(item.count) || 0
  }

  return {
    usage,
    requests,
  }
}

function getSummarySparkline(
  key: string,
  sparklineData: Record<SummarySparklineKey, number[]>
): number[] | undefined {
  if (key === 'usage') return sparklineData.usage
  if (key === 'requests') return sparklineData.requests
  return undefined
}

function getRunwayDays(
  remainQuota: number,
  recentUsage: number
): number | null {
  if (remainQuota <= 0 || recentUsage <= 0) return null
  const days = remainQuota / recentUsage
  if (!Number.isFinite(days)) return null
  return days
}

/**
 * Balance, usage, and request metrics shared by the overview card and the
 * API key page, so both surfaces render the same three panels.
 */
export function useSummaryMetrics(): SummaryMetrics {
  const user = useAuthStore((state) => state.auth.user)
  const { status, loading } = useStatus()

  const summaryTimeRange = useMemo(() => computeTimeRange(1), [])
  const remainQuota = Number(user?.quota_display ?? 0)
  const usedQuota = Number(user?.used_quota_display ?? 0)
  const requestCount = Number(user?.request_count ?? 0)

  const usageTrendQuery = useQuery({
    queryKey: [
      'dashboard',
      'overview',
      'summary-sparklines',
      summaryTimeRange.start_timestamp,
      summaryTimeRange.end_timestamp,
    ],
    queryFn: async () =>
      getUserQuotaDates({
        start_timestamp: summaryTimeRange.start_timestamp,
        end_timestamp: summaryTimeRange.end_timestamp,
        default_time: 'hour',
      }),
    staleTime: 60 * 1000,
  })

  const usageTrend = usageTrendQuery.data?.data ?? EMPTY_USAGE_TREND

  const sparklineData = useMemo(
    () =>
      buildSummarySparklines(
        usageTrend,
        summaryTimeRange.start_timestamp,
        summaryTimeRange.end_timestamp
      ),
    [
      summaryTimeRange.end_timestamp,
      summaryTimeRange.start_timestamp,
      usageTrend,
    ]
  )

  const recentUsage = useMemo(
    () =>
      usageTrend.reduce(
        (total, item) => total + (Number(item.quota_display) || 0),
        0
      ),
    [usageTrend]
  )

  const currencyEnabledFromStore = isCurrencyDisplayEnabled()
  const statusCurrencyFlag =
    typeof status?.display_in_currency === 'boolean'
      ? Boolean(status.display_in_currency)
      : undefined
  const currencyEnabled =
    statusCurrencyFlag !== undefined
      ? statusCurrencyFlag
      : currencyEnabledFromStore
  const currencyLabel = currencyEnabled ? getCurrencyLabel() : 'Tokens'

  const configs = useSummaryCardsConfig({
    todayUsageDisplay: formatQuota(recentUsage),
    usedDisplay: formatQuota(usedQuota),
    requestCountDisplay: formatNumber(requestCount),
    currencyEnabled,
    currencyLabel,
  })

  const items = useMemo(
    () =>
      configs.map((config, index) => ({
        key: config.key,
        title: config.title,
        value: config.value,
        description: config.description,
        icon: config.icon,
        tone: SUMMARY_METRIC_TONES[index] ?? 'accent-3',
        sparkline:
          config.key === 'todayUsage'
            ? sparklineData.usage
            : getSummarySparkline(config.key, sparklineData),
      })),
    [configs, sparklineData]
  )

  return {
    items,
    loading,
    usage: {
      remainQuota,
      recentUsage,
      runwayDays: getRunwayDays(remainQuota, recentUsage),
    },
  }
}
