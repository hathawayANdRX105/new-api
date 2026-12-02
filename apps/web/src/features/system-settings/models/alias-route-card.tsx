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
import { memo } from 'react'

import { Badge } from '@/components/ui/badge'
import { cn } from '@/lib/utils'
import { getLobeIcon } from '@/lib/lobe-icon'
import { resolveModelIconKey } from '@/lib/model-icon'

import type { AliasRouteSummary } from './api-alias-routes'

type AliasRouteCardProps = {
  summary: AliasRouteSummary
  onSelect: (alias: string) => void
  pricing: { mode: string; detail: string } | null
  statusLabel: { enabled: string; disabled: string }
  labels: {
    contextTiers: string
    priorityWeight: string
  }
}

/** 卡片各分区展示上限：超出部分折叠为 +N 计数徽章。 */
const MAX_MAPPING_BADGES = 5
const MAX_GROUP_BADGES = 3

/**
 * Deterministic hue per label: identical labels share one color across every
 * card, and no numeric ids leak into the UI.
 */
function hueColor(label: string): string {
  let hash = 0
  for (let i = 0; i < label.length; i++) {
    hash = (hash * 31 + label.charCodeAt(i)) >>> 0
  }
  return `hsl(${hash % 360} 65% 55%)`
}

/**
 * Icon slot shared by the card and the plaza row: an explicit metadata icon
 * (URL or @lobehub/icons key) wins, then a brand inferred from the alias or
 * upstream model name, then a first-letter placeholder.
 */
export function AliasRouteIcon({
  icon,
  alias,
  upstreamModel,
}: {
  icon?: string
  alias: string
  upstreamModel?: string
}) {
  const iconKey =
    icon || resolveModelIconKey(alias) || resolveModelIconKey(upstreamModel)

  if (iconKey?.startsWith('http')) {
    return <img src={iconKey} alt='' className='size-7 shrink-0 rounded-md' />
  }
  if (iconKey) return getLobeIcon(iconKey, 28)
  return (
    <div className='bg-muted text-muted-foreground flex size-7 shrink-0 items-center justify-center rounded-md text-xs font-semibold'>
      {alias.slice(0, 1).toUpperCase()}
    </div>
  )
}

/** Outline badge with a deterministic color dot; dots are decorative. */
const DotBadge = memo(function DotBadge({
  label,
  className,
}: {
  label: string
  className?: string
}) {
  return (
    <Badge variant='outline' className={className}>
      <span
        aria-hidden
        className='size-1.5 shrink-0 rounded-full'
        style={{ background: hueColor(label) }}
      />
      {label}
    </Badge>
  )
})

/**
 * Alias enable state: transparent chip, green text when enabled, muted gray
 * "not enabled" otherwise.
 */
const StatusBadge = memo(function StatusBadge({
  enabled,
  label,
}: {
  enabled: boolean
  label: { enabled: string; disabled: string }
}) {
  return (
    <Badge
      variant='ghost'
      className={cn(
        'shrink-0',
        enabled ? 'text-success hover:text-success' : 'text-muted-foreground'
      )}
    >
      {enabled ? label.enabled : label.disabled}
    </Badge>
  )
})

/** Row 1: icon, alias name, price summary under the name, status chip right. */
const HeaderRow = memo(function HeaderRow({
  summary,
  pricingDetail,
  statusLabel,
}: {
  summary: AliasRouteSummary
  pricingDetail: string | null
  statusLabel: { enabled: string; disabled: string }
}) {
  return (
    <div className='mb-3 flex items-start justify-between gap-3'>
      <div className='flex min-w-0 items-center gap-2'>
        <AliasRouteIcon
          icon={summary.icon}
          alias={summary.alias}
          upstreamModel={summary.route_models?.[0]?.upstream_model}
        />
        <div className='min-w-0'>
          <div className='truncate text-sm font-medium'>{summary.alias}</div>
          {pricingDetail && (
            <div className='text-muted-foreground mt-0.5 truncate text-xs'>
              {pricingDetail}
            </div>
          )}
        </div>
      </div>
      <StatusBadge enabled={summary.status === 1} label={statusLabel} />
    </div>
  )
})

/** Row 2: channel → upstream-model mappings, cap with +N overflow. */
const MappingRow = memo(function MappingRow({
  routeModels,
}: {
  routeModels: NonNullable<AliasRouteSummary['route_models']>
}) {
  return (
    <div className='mb-4 mt-4'>
      <div className='flex flex-wrap gap-1'>
        {routeModels.slice(0, MAX_MAPPING_BADGES).map((route) => (
          <Badge
            key={`${route.channel_id}|${route.upstream_model}`}
            variant='outline'
          >
            {route.channel_name} → {route.upstream_model}
          </Badge>
        ))}
        {routeModels.length > MAX_MAPPING_BADGES && (
          <Badge variant='outline'>
            +{routeModels.length - MAX_MAPPING_BADGES}
          </Badge>
        )}
      </div>
    </div>
  )
})

/** Row 3: tier/billing chips then visible groups, each with a color dot. */
const MetaRow = memo(function MetaRow({
  tierLabel,
  modeLabel,
  groups,
}: {
  tierLabel: string
  modeLabel: string | null
  groups: string[]
}) {
  return (
    <div className='mb-4 flex flex-wrap items-center gap-1.5'>
      <DotBadge label={tierLabel} />
      {modeLabel && <DotBadge label={modeLabel} />}
      {groups.slice(0, MAX_GROUP_BADGES).map((group) => (
        <DotBadge key={group} label={group} />
      ))}
      {groups.length > MAX_GROUP_BADGES && (
        <Badge variant='outline'>+{groups.length - MAX_GROUP_BADGES}</Badge>
      )}
    </div>
  )
})

/** Row 4: description clamped to three lines with ellipsis. */
const DescriptionText = memo(function DescriptionText({
  description,
}: {
  description: string
}) {
  return (
    <div className='text-muted-foreground line-clamp-3 text-xs'>
      {description}
    </div>
  )
})

/**
 * One alias in the route-units grid. Memoized so typing in the filter box
 * only re-renders the cards whose data actually changed; composed from row
 * components so each section stays independent.
 */
export const AliasRouteCard = memo(function AliasRouteCard({
  summary,
  onSelect,
  pricing,
  statusLabel,
  labels,
}: AliasRouteCardProps) {
  const routeModels = summary.route_models ?? []
  const tierLabel =
    summary.context_layer_count > 0 ? labels.contextTiers : labels.priorityWeight

  return (
    <button
      type='button'
      onClick={() => onSelect(summary.alias)}
      className='mb-3 block w-full break-inside-avoid rounded-xl border bg-background/40 p-4 text-left transition-colors hover:bg-muted/40'
    >
      <HeaderRow
        summary={summary}
        pricingDetail={pricing?.detail ?? null}
        statusLabel={statusLabel}
      />
      <MappingRow routeModels={routeModels} />
      <MetaRow
        tierLabel={tierLabel}
        modeLabel={pricing?.mode ?? null}
        groups={summary.visible_groups}
      />
      {summary.description && <DescriptionText description={summary.description} />}
    </button>
  )
})
