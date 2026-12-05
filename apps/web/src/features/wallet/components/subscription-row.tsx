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
import { useTranslation } from 'react-i18next'

import { StatusBadge } from '@/components/status-badge'
import { Progress } from '@/components/ui/progress'
import { RequestCountBars } from '@/features/subscriptions/components/request-count-bars'
import type { UserSubscriptionRecord } from '@/features/subscriptions/types'
import { formatQuota } from '@/lib/format'

interface SubscriptionRowProps {
  record: UserSubscriptionRecord
  planTitle: string
  /**
   * Seconds since epoch, captured once per render by the list that owns the
   * rows. Rows never read the clock themselves, so every row in one render
   * agrees on what "expired" and "days remaining" mean.
   */
  now: number
}

export function SubscriptionRow(props: SubscriptionRowProps) {
  const { t } = useTranslation()

  // ---------------------------------------------------------------------------
  // Derived state
  // ---------------------------------------------------------------------------
  // Everything below is a pure function of the record plus the shared `now`
  // timestamp; no fetching, no clock reads, no side effects.

  const subscription = props.record.subscription
  const totalAmount = Number(
    subscription?.amount_total_display ?? subscription?.amount_total ?? 0
  )
  const usedAmount = Number(
    subscription?.amount_used_display ?? subscription?.amount_used ?? 0
  )
  const remainAmount =
    totalAmount > 0 ? Math.max(0, totalAmount - usedAmount) : 0
  // Same display basis as the numbers above: prefer the backend-converted
  // `_display` fields, otherwise the progress bar percentage would not match
  // the rendered used/total figures.
  const usagePercent =
    totalAmount > 0 ? Math.round((usedAmount / totalAmount) * 100) : 0
  const endTime = subscription?.end_time || 0
  const remainDays =
    endTime > 0 ? Math.max(0, Math.ceil((endTime - props.now) / 86400)) : 0
  const isExpired = endTime > 0 && endTime < props.now
  const isCancelled = subscription?.status === 'cancelled'
  const isActive = subscription?.status === 'active' && !isExpired
  const nextResetTime = subscription?.next_reset_time ?? 0

  let statusBadge = (
    <StatusBadge label={t('Expired')} variant='neutral' copyable={false} />
  )
  if (isActive) {
    statusBadge = (
      <StatusBadge label={t('Active')} variant='success' copyable={false} />
    )
  } else if (isCancelled) {
    statusBadge = (
      <StatusBadge label={t('Cancelled')} variant='neutral' copyable={false} />
    )
  }

  let endTimeLabel = t('Expired at')
  if (isActive) {
    endTimeLabel = t('Until')
  } else if (isCancelled) {
    endTimeLabel = t('Cancelled at')
  }

  // ---------------------------------------------------------------------------
  // Render
  // ---------------------------------------------------------------------------

  return (
    <div className='bg-card-surface rounded-md border p-3 text-xs'>
      <div className='flex items-center justify-between'>
        <div className='flex items-center gap-2'>
          <span className='font-medium'>
            {props.planTitle
              ? `${props.planTitle} · ${t('Subscription')} #${subscription?.id}`
              : `${t('Subscription')} #${subscription?.id}`}
          </span>
          {statusBadge}
        </div>
        {isActive &&
          (endTime > 0 ? (
            <span className='text-muted-foreground'>
              {t('{{count}} days remaining', { count: remainDays })}
            </span>
          ) : (
            <span className='text-muted-foreground'>{t('No time limit')}</span>
          ))}
      </div>
      <div className='text-muted-foreground mt-1.5'>
        {endTime > 0 ? (
          <>
            {endTimeLabel} {new Date(endTime * 1000).toLocaleString()}
          </>
        ) : (
          t('No time limit')
        )}
      </div>
      {isActive && nextResetTime > 0 && (
        <div className='text-muted-foreground mt-1'>
          {t('Next reset')}: {new Date(nextResetTime * 1000).toLocaleString()}
        </div>
      )}
      {(subscription?.request_counters?.length || 0) > 0 ? (
        <RequestCountBars
          counters={subscription?.request_counters}
          className='mt-2'
        />
      ) : (
        <>
          <div className='text-muted-foreground mt-1'>
            {t('Total Quota')}:{' '}
            {totalAmount > 0 ? (
              <span>
                {formatQuota(usedAmount)}/{formatQuota(totalAmount)} ·{' '}
                {t('Remaining')} {formatQuota(remainAmount)}
              </span>
            ) : (
              t('Unlimited')
            )}
            {totalAmount > 0 && (
              <span className='ml-2'>
                {t('Used')} {usagePercent}%
              </span>
            )}
          </div>
          {totalAmount > 0 && isActive && (
            <Progress value={usagePercent} className='mt-2 h-1.5' />
          )}
        </>
      )}
    </div>
  )
}