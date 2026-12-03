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
import { AlertCircle, Database, RefreshCw } from 'lucide-react'
import { memo, useEffect, useMemo, useState } from 'react'
import { useTranslation } from 'react-i18next'

import { Button } from '@/components/ui/button'
import {
  Empty,
  EmptyDescription,
  EmptyHeader,
  EmptyMedia,
  EmptyTitle,
} from '@/components/ui/empty'
import { Progress } from '@/components/ui/progress'
import { Skeleton } from '@/components/ui/skeleton'
import { useMediaQuery } from '@/hooks'
import { toIntlLocale } from '@/i18n/languages'
import { getUserGroups } from '@/lib/api'
import dayjs from '@/lib/dayjs'
import { formatQuota } from '@/lib/format'
import { cn } from '@/lib/utils'

import { getAllApiKeys } from '../api'
import { API_KEY_STATUS, ERROR_MESSAGES } from '../constants'
import type { ApiKey } from '../types'
import { ApiKeyActions } from './api-key-actions'
import { ApiKeyGroupCell } from './api-key-group-cell'
import { ApiKeyTimestampCell } from './api-key-timestamp-cell'
import {
  ApiKeyCell,
  IpRestrictionsCell,
  ModelLimitsCell,
} from './api-keys-cells'
import { useApiKeys } from './api-keys-provider'

const API_KEYS_SKELETON_IDS = Array.from(
  { length: 6 },
  (_, index) => `api-key-skeleton-${index + 1}`
)

function useGroupRatios(): Record<string, number | string> {
  const { data } = useQuery({
    queryKey: ['user-groups'],
    queryFn: getUserGroups,
    staleTime: 0,
    select: (res) => {
      if (!res.success || !res.data) return {}
      const ratios: Record<string, number | string> = {}
      for (const [group, info] of Object.entries(res.data)) {
        if (typeof info.ratio === 'number' || typeof info.ratio === 'string') {
          ratios[group] = info.ratio
        }
      }
      return ratios
    },
  })

  return data ?? {}
}

function isDisabledApiKey(apiKey: ApiKey) {
  return apiKey.status !== API_KEY_STATUS.ENABLED
}

function getQuotaBarClass(remainingPercent: number): string {
  if (remainingPercent <= 10) return 'bg-rose-500'
  if (remainingPercent <= 30) return 'bg-amber-500'
  return 'bg-emerald-500'
}

function ApiKeysListSkeleton() {
  return (
    <div className='divide-border overflow-hidden rounded-lg border'>
      {API_KEYS_SKELETON_IDS.map((id) => (
        <div key={id} className='space-y-2 border-b px-3 py-3 last:border-b-0'>
          <div className='flex items-center justify-between gap-3'>
            <Skeleton className='h-4 w-36' />
            <Skeleton className='h-5 w-16 rounded-md' />
          </div>
          <Skeleton className='h-4 w-52' />
          <Skeleton className='h-3 w-64' />
        </div>
      ))}
    </div>
  )
}

type ApiKeyRowProps = {
  apiKey: ApiKey
  now?: number
  locale?: string
  groupRatios: Record<string, number | string>
  shouldReduceMotion: boolean
}

const ApiKeyRow = memo(function ApiKeyRow({
  apiKey,
  now,
  locale,
  groupRatios,
  shouldReduceMotion,
}: ApiKeyRowProps) {
  const { t } = useTranslation()
  const total =
    (apiKey.used_quota_display ?? 0) + (apiKey.remain_quota_display ?? 0)
  const remaining = apiKey.remain_quota_display ?? 0
  const remainingPercent = total > 0 ? (remaining / total) * 100 : 0
  const quotaBarClass = getQuotaBarClass(remainingPercent)
  const hasModelLimits = apiKey.model_limits_enabled && !!apiKey.model_limits
  const hasIpRestriction = !!apiKey.allow_ips
  const hasExpiry = apiKey.expired_time !== -1

  return (
    <li
      data-api-key-id={apiKey.id}
      data-api-key-name={apiKey.name}
      className={cn(
        'content-auto flex items-start gap-2 px-3 py-3 transition-colors',
        isDisabledApiKey(apiKey) && 'opacity-70'
      )}
    >
      <div className='min-w-0 flex-1 space-y-1.5'>
        <div className='flex flex-wrap items-center gap-2'>
          <span className='truncate text-sm font-semibold'>{apiKey.name}</span>
          <ApiKeyGroupCell
            group={apiKey.group ?? ''}
            ratio={groupRatios[apiKey.group ?? '']}
            crossGroupRetry={apiKey.cross_group_retry}
            shouldReduceMotion={shouldReduceMotion}
          />
        </div>

        <div className='flex min-w-0 items-center gap-2'>
          <ApiKeyCell apiKey={apiKey} />
        </div>

        {!apiKey.unlimited_quota && total > 0 && (
          <div className='flex max-w-md items-center gap-2'>
            <Progress
              value={remainingPercent}
              className='h-1 flex-1'
              indicatorClassName={cn('h-full transition-all', quotaBarClass)}
            />
            <span className='text-muted-foreground shrink-0 text-[11px] tabular-nums'>
              {formatQuota(remaining)}
              <span className='font-normal'>{' / '}</span>
              {formatQuota(total)}
            </span>
          </div>
        )}

        <div className='text-muted-foreground flex flex-wrap items-center gap-x-4 gap-y-1 text-xs'>
          {hasModelLimits && (
            <span className='flex items-center gap-1.5'>
              <span>{t('Models')}</span>
              <ModelLimitsCell apiKey={apiKey} />
            </span>
          )}

          {hasIpRestriction && (
            <span className='flex items-center gap-1.5'>
              <span>{t('IP Restriction')}</span>
              <IpRestrictionsCell apiKey={apiKey} />
            </span>
          )}

          <span className='tabular-nums'>
            {dayjs(apiKey.created_time * 1000).format('YYYY.MM.DD')}
          </span>

          {hasExpiry && now !== undefined && (
            <span className='flex items-center gap-1.5'>
              <span>{t('Expires')}</span>
              <ApiKeyTimestampCell
                timestamp={apiKey.expired_time}
                now={now}
                locale={locale}
                justNowLabel={t('Just now')}
                className='text-muted-foreground'
              />
            </span>
          )}
        </div>
      </div>

      <ApiKeyActions apiKey={apiKey} />
    </li>
  )
})

export function ApiKeysList() {
  const { t, i18n } = useTranslation()
  const { refreshTrigger } = useApiKeys()
  const groupRatios = useGroupRatios()
  const shouldReduceMotion = useMediaQuery('(prefers-reduced-motion: reduce)')
  const locale = toIntlLocale(i18n.resolvedLanguage || i18n.language)
  // 时钟只喂给有过期时间的行；其余行不因每 30 秒的 tick 重渲染。
  const [now, setNow] = useState(() => Date.now())

  useEffect(() => {
    const intervalId = window.setInterval(() => {
      setNow(Date.now())
    }, 30_000)

    return () => window.clearInterval(intervalId)
  }, [])

  const { data, isLoading, isFetching, isError, refetch } = useQuery({
    queryKey: ['keys', 'all', refreshTrigger],
    queryFn: async () => {
      const result = await getAllApiKeys()
      if (!result.success) {
        throw new Error(result.message || ERROR_MESSAGES.LOAD_FAILED)
      }
      return result.data ?? { items: [], total: 0 }
    },
  })

  const apiKeys = useMemo(() => data?.items ?? [], [data])

  if (isLoading) return <ApiKeysListSkeleton />

  if (isError) {
    return (
      <div className='rounded-lg border p-8'>
        <Empty className='border-none p-0'>
          <EmptyHeader>
            <EmptyMedia variant='icon'>
              <AlertCircle className='size-6' />
            </EmptyMedia>
            <EmptyTitle>{t('Failed to load API keys')}</EmptyTitle>
            <EmptyDescription>
              <Button
                variant='outline'
                size='sm'
                onClick={() => void refetch()}
                disabled={isFetching}
              >
                <RefreshCw data-icon='inline-start' />
                {t('Retry')}
              </Button>
            </EmptyDescription>
          </EmptyHeader>
        </Empty>
      </div>
    )
  }

  if (!apiKeys.length) {
    return (
      <div className='rounded-lg border p-8'>
        <Empty className='border-none p-0'>
          <EmptyHeader>
            <EmptyMedia variant='icon'>
              <Database className='size-6' />
            </EmptyMedia>
            <EmptyTitle>{t('No API Keys Found')}</EmptyTitle>
            <EmptyDescription>
              {t(
                'No API keys available. Create your first API key to get started.'
              )}
            </EmptyDescription>
          </EmptyHeader>
        </Empty>
      </div>
    )
  }

  return (
    <div className='flex min-h-0 flex-1 flex-col gap-2'>
      <div className='text-muted-foreground flex items-center justify-between gap-3 text-xs'>
        <span>
          {t('Total')} {apiKeys.length}
        </span>
      </div>

      <ul className='divide-border min-h-0 flex-1 divide-y overflow-auto rounded-lg border'>
        {apiKeys.map((apiKey) => (
          <ApiKeyRow
            key={apiKey.id}
            apiKey={apiKey}
            now={apiKey.expired_time !== -1 ? now : undefined}
            locale={locale}
            groupRatios={groupRatios}
            shouldReduceMotion={shouldReduceMotion}
          />
        ))}
      </ul>
    </div>
  )
}
