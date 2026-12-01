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

/**
 * One alias in the route-units grid. Memoized so typing in the filter box
 * only re-renders the cards whose data actually changed.
 */
export const AliasRouteCard = memo(function AliasRouteCard({
  summary,
  onSelect,
  pricing,
  statusLabel,
  labels,
}: AliasRouteCardProps) {
  const routeModels = summary.route_models ?? []

  return (
    <button
      type='button'
      onClick={() => onSelect(summary.alias)}
      className='mb-3 block w-full break-inside-avoid rounded-xl border bg-background/40 p-3 text-left transition-colors hover:bg-muted/40'
    >
      <div className='flex items-start justify-between gap-3'>
        <div className='flex min-w-0 items-center gap-2'>
          <AliasRouteIcon
            icon={summary.icon}
            alias={summary.alias}
            upstreamModel={routeModels[0]?.upstream_model}
          />
          <div className='min-w-0'>
            <div className='truncate text-sm font-medium'>{summary.alias}</div>
            {summary.description && (
              <div className='text-muted-foreground mt-0.5 line-clamp-2 text-xs'>
                {summary.description}
              </div>
            )}
          </div>
        </div>
        <Badge variant={summary.status === 1 ? 'default' : 'outline'}>
          {summary.status === 1 ? statusLabel.enabled : statusLabel.disabled}
        </Badge>
      </div>

      <div className='flex flex-wrap gap-1'>
        {routeModels.slice(0, 3).map((route) => (
          <Badge
            key={`${route.channel_id}|${route.upstream_model}`}
            variant='outline'
          >
            {route.channel_name} → {route.upstream_model}
          </Badge>
        ))}
        {routeModels.length > 3 && (
          <Badge variant='outline'>+{routeModels.length - 3}</Badge>
        )}
      </div>

      <div className='text-muted-foreground flex flex-wrap items-center gap-1.5 text-xs'>
        <Badge variant='secondary'>
          {summary.context_layer_count > 0
            ? labels.contextTiers
            : labels.priorityWeight}
        </Badge>
        {pricing && <Badge variant='secondary'>{pricing.mode}</Badge>}
        {pricing?.detail && <span>{pricing.detail}</span>}
        <span>
          · {summary.enabled_member_count}/{summary.member_count}
        </span>
      </div>

      <div className='flex flex-wrap gap-1'>
        {summary.visible_groups.map((group) => (
          <Badge key={group} variant='outline'>
            {group}
          </Badge>
        ))}
      </div>
    </button>
  )
})