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
import { useEffect, useMemo, useRef, useState } from 'react'
import { useQuery, useQueryClient } from '@tanstack/react-query'
import {
  ChevronLeft,
  ChevronRight,
  ChevronsLeft,
  ChevronsRight,
  Loader2,
  Plus,
  RefreshCw,
} from 'lucide-react'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'

import { Button } from '@/components/ui/button'
import { PageScrollButtons } from '@/components/page-scroll-buttons'
import {
  Select,
  SelectContent,
  SelectGroup,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from '@/components/ui/select'
import { getPageNumbers } from '@/lib/utils'
import { scrollPageToEdge } from '@/lib/page-scroll'
import { SettingsPageActionsPortal } from '../components/settings-page-context'
import { SettingsSection } from '../components/settings-section'
import {
  listAliasRoutes,
  syncAliasRoutes,
  type AliasRouteSummary,
} from './api-alias-routes'
import { AliasRouteCard } from './alias-route-card'
import { AliasRouteCreateDialog } from './alias-route-create-dialog'
import { AliasRouteDialog } from './alias-route-dialog'
import { RouteUnitsFloatingFilter } from './route-units-floating-filter'
import { formatPricingNumber } from './pricing-format'

interface RouteUnitsSectionProps {
  active?: boolean
}

function pricingSummary(
  pricing: AliasRouteSummary['base_pricing'],
  t: (key: string) => string,
): { mode: string; detail: string } | null {
  if (!pricing) return null
  const mode =
    pricing.billing_mode || (pricing.quota_type === 1 ? 'per-request' : 'per-token')
  if (mode === 'tiered_expr') return { mode: t('Expression'), detail: '' }
  if (mode === 'context_tier') return { mode: t('Per-token context tiers'), detail: '' }
  if (mode === 'context_tier_per_call') {
    return { mode: t('Per-call context tiers'), detail: '' }
  }
  if (mode === 'per-request') {
    return {
      mode: t('Per-request'),
      detail: `$${formatPricingNumber(pricing.model_price)} / ${t('request')}`,
    }
  }
  const input = pricing.model_ratio * 2
  const output = input * (pricing.completion_ratio || 1)
  return {
    mode: t('Per-token'),
    detail: `${t('Input')} $${formatPricingNumber(input)} · ${t('Output')} $${formatPricingNumber(output)}`,
  }
}

export function RouteUnitsSection({ active = true }: RouteUnitsSectionProps) {
  const { t } = useTranslation()
  const queryClient = useQueryClient()
  const summariesQuery = useQuery({
    queryKey: ['alias-routes'],
    queryFn: listAliasRoutes,
  })
  const [selectedAlias, setSelectedAlias] = useState<string | null>(null)
  const [aliasSearch, setAliasSearch] = useState('')
  const [selectedAliases, setSelectedAliases] = useState<Set<string>>(() => new Set())
  const [channelSearch, setChannelSearch] = useState('')
  const [selectedChannelIds, setSelectedChannelIds] = useState<Set<number>>(() => new Set())
  const [createOpen, setCreateOpen] = useState(false)
  const [syncing, setSyncing] = useState(false)
  const [page, setPage] = useState(1)
  const [pageSize, setPageSize] = useState(24)
  const contentRef = useRef<HTMLDivElement>(null)

  const summaries = summariesQuery.data ?? []
  const channelOptions = useMemo(() => {
    const byId = new Map<number, { channelId: number; name: string }>()
    for (const summary of summaries) {
      for (const channel of summary.channels) {
        if (!byId.has(channel.channel_id)) {
          byId.set(channel.channel_id, {
            channelId: channel.channel_id,
            name: channel.channel_name,
          })
        }
      }
    }
    return Array.from(byId.values()).sort((a, b) => a.channelId - b.channelId)
  }, [summaries])

  const filtered = useMemo(() => {
    const aliasQuery = aliasSearch.trim().toLowerCase()
    const channelQuery = channelSearch.trim().toLowerCase()
    return summaries.filter((summary) => {
      if (selectedAliases.size > 0 && !selectedAliases.has(summary.alias)) return false
      if (
        selectedChannelIds.size > 0 &&
        !summary.channels.some((channel) => selectedChannelIds.has(channel.channel_id))
      ) {
        return false
      }
      if (
        aliasQuery &&
        !`${summary.alias} ${summary.description || ''} ${summary.tags || ''}`
          .toLowerCase()
          .includes(aliasQuery)
      ) {
        return false
      }
      if (
        channelQuery &&
        !summary.channels.some(
          (channel) =>
            channel.channel_name.toLowerCase().includes(channelQuery) ||
            String(channel.channel_id).includes(channelQuery),
        )
      ) {
        return false
      }
      return true
    })
  }, [summaries, aliasSearch, selectedAliases, channelSearch, selectedChannelIds])

  const pageCount = Math.max(1, Math.ceil(filtered.length / pageSize))
  const currentPage = Math.min(page, pageCount)
  const pagedSummaries = filtered.slice((currentPage - 1) * pageSize, currentPage * pageSize)
  const pageNumbers = getPageNumbers(currentPage, pageCount)

  useEffect(() => {
    setPage(1)
  }, [aliasSearch, selectedAliases, channelSearch, selectedChannelIds])

  const scrollContent = (toTop: boolean) =>
    scrollPageToEdge(contentRef.current, toTop)

  const toggleAlias = (alias: string) => {
    setSelectedAliases((previous) => {
      const next = new Set(previous)
      if (next.has(alias)) next.delete(alias)
      else next.add(alias)
      return next
    })
  }

  const toggleChannel = (channelId: number) => {
    setSelectedChannelIds((previous) => {
      const next = new Set(previous)
      if (next.has(channelId)) next.delete(channelId)
      else next.add(channelId)
      return next
    })
  }

  const syncFromChannels = async () => {
    setSyncing(true)
    try {
      const result = await syncAliasRoutes()
      toast.success(
        t('Synced {{aliases}} aliases and {{members}} members', {
          aliases: result.aliases,
          members: result.members,
        }),
      )
      await queryClient.invalidateQueries({ queryKey: ['alias-routes'] })
    } finally {
      setSyncing(false)
    }
  }

  return (
    <SettingsSection title={t('Route Units')}>
      <SettingsPageActionsPortal>
        <Button
          type='button'
          size='sm'
          variant='outline'
          className='max-sm:px-2'
          onClick={() => void syncFromChannels()}
          disabled={syncing}
        >
          <RefreshCw
            data-icon='inline-start'
            className={syncing ? 'animate-spin' : undefined}
          />
          <span className='hidden sm:inline'>{t('Sync from channels')}</span>
          <span className='sr-only sm:hidden'>{t('Sync from channels')}</span>
        </Button>
        <Button
          type='button'
          size='sm'
          className='max-sm:px-2'
          onClick={() => setCreateOpen(true)}
        >
          <Plus data-icon='inline-start' />
          <span className='hidden sm:inline'>{t('New alias')}</span>
          <span className='sr-only sm:hidden'>{t('New alias')}</span>
        </Button>
      </SettingsPageActionsPortal>

      <RouteUnitsFloatingFilter
        active={active && selectedAlias === null && !createOpen}
        aliasSearch={aliasSearch}
        onAliasSearchChange={setAliasSearch}
        aliases={summaries.map((summary) => summary.alias)}
        selectedAliases={selectedAliases}
        onToggleAlias={toggleAlias}
        onClearAliases={() => setSelectedAliases(new Set())}
        channelSearch={channelSearch}
        onChannelSearchChange={setChannelSearch}
        channels={channelOptions}
        selectedChannelIds={selectedChannelIds}
        onToggleChannel={toggleChannel}
        onClearChannels={() => setSelectedChannelIds(new Set())}
        onRefresh={() => void summariesQuery.refetch()}
        loading={summariesQuery.isFetching}
      />

      <div ref={contentRef} className='pb-24'>
        {summariesQuery.isLoading ? (
          <div className='flex items-center justify-center gap-2 py-10'>
            <Loader2 className='size-5 animate-spin' />
            <span className='text-muted-foreground text-sm'>{t('Loading')}…</span>
          </div>
        ) : filtered.length === 0 ? (
          <div className='text-muted-foreground py-10 text-center text-sm'>
            {t('No matching results')}
          </div>
        ) : (
          <>
          <div className='columns-1 gap-3 md:columns-2 xl:columns-3'>
              {pagedSummaries.map((summary) => (
                <AliasRouteCard
                  key={summary.alias}
                  summary={summary}
                  onSelect={setSelectedAlias}
                  pricing={pricingSummary(summary.base_pricing, t)}
                  statusLabel={{
                    enabled: t('Enabled'),
                    disabled: t('Not enabled'),
                  }}
                  labels={{
                    contextTiers: t('Context tiers'),
                    priorityWeight: t('Priority weight'),
                  }}
                />
              ))}
          </div>
          <div className='mt-4 flex flex-wrap items-center justify-end gap-1.5 sm:gap-2'>
            <div className='text-muted-foreground flex shrink-0 items-baseline gap-1.5 text-xs font-medium whitespace-nowrap sm:text-sm'>
              <span className='max-sm:hidden'>{t('Total:')}</span>
              <span className='text-foreground tabular-nums'>
                {filtered.length.toLocaleString()}
              </span>
            </div>
            <Select
              value={String(pageSize)}
              onValueChange={(value) => {
                setPageSize(Number(value))
                setPage(1)
              }}
            >
              <SelectTrigger className='text-foreground h-8 w-[64px] font-medium tabular-nums sm:w-[70px]'>
                <SelectValue placeholder={pageSize} />
              </SelectTrigger>
              <SelectContent side='top' alignItemWithTrigger={false}>
                <SelectGroup>
                  {[10, 20, 30, 40, 50, 100].map((size) => (
                    <SelectItem key={size} value={String(size)}>
                      {size}
                    </SelectItem>
                  ))}
                </SelectGroup>
              </SelectContent>
            </Select>
            <div className='flex items-center gap-1'>
              <Button
                variant='outline'
                className='text-muted-foreground hover:text-foreground disabled:text-muted-foreground/50 size-8 p-0 max-sm:hidden'
                onClick={() => setPage(1)}
                disabled={currentPage <= 1}
              >
                <span className='sr-only'>{t('Go to first page')}</span>
                <ChevronsLeft className='size-4' />
              </Button>
              <Button
                variant='outline'
                className='text-muted-foreground hover:text-foreground disabled:text-muted-foreground/50 size-8 p-0 max-sm:size-7'
                onClick={() => setPage((value) => Math.max(1, value - 1))}
                disabled={currentPage <= 1}
              >
                <span className='sr-only'>{t('Go to previous page')}</span>
                <ChevronLeft className='size-4' />
              </Button>
              {pageNumbers.map((pageNumber, index) =>
                pageNumber === '...' ? (
                  <span
                    key={`ellipsis-${index < pageNumbers.length / 2 ? 'start' : 'end'}`}
                    className='text-muted-foreground/60 px-1 text-sm'
                  >
                    ...
                  </span>
                ) : (
                  <Button
                    key={pageNumber}
                    variant={currentPage === pageNumber ? 'default' : 'outline'}
                    className='h-8 min-w-8 px-2 tabular-nums max-sm:h-7 max-sm:min-w-7'
                    onClick={() => setPage(Number(pageNumber))}
                  >
                    {pageNumber}
                  </Button>
                ),
              )}
              <Button
                variant='outline'
                className='text-muted-foreground hover:text-foreground disabled:text-muted-foreground/50 size-8 p-0 max-sm:size-7'
                onClick={() => setPage((value) => Math.min(pageCount, value + 1))}
                disabled={currentPage >= pageCount}
              >
                <span className='sr-only'>{t('Go to next page')}</span>
                <ChevronRight className='size-4' />
              </Button>
              <Button
                variant='outline'
                className='text-muted-foreground hover:text-foreground disabled:text-muted-foreground/50 size-8 p-0 max-sm:hidden'
                onClick={() => setPage(pageCount)}
                disabled={currentPage >= pageCount}
              >
                <span className='sr-only'>{t('Go to last page')}</span>
                <ChevronsRight className='size-4' />
              </Button>
            </div>
          </div>
          </>
        )}
      </div>

      <PageScrollButtons
        onTop={() => scrollContent(true)}
        onBottom={() => scrollContent(false)}
      />

      <AliasRouteDialog
        open={selectedAlias !== null}
        onOpenChange={(open) => {
          if (!open) setSelectedAlias(null)
        }}
        alias={selectedAlias}
        onSaved={() => void queryClient.invalidateQueries({ queryKey: ['alias-routes'] })}
      />

      <AliasRouteCreateDialog
        open={createOpen}
        onOpenChange={setCreateOpen}
        onCreated={() =>
          void queryClient.invalidateQueries({ queryKey: ['alias-routes'] })
        }
      />
    </SettingsSection>
  )
}
