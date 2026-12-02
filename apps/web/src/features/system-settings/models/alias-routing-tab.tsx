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
import { Plus, Trash2 } from 'lucide-react'
import { useState } from 'react'
import { useTranslation } from 'react-i18next'

import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { ComboboxInput } from '@/components/ui/combobox-input'
import { Tabs, TabsList, TabsTrigger } from '@/components/ui/tabs'
import type { Channel } from '@/features/channels/types'

import type {
  AliasRouteLayerDetail,
  AliasRouteMemberDetail,
} from './api-alias-routes'
import { toMemberPricingSnapshot, type MemberDraft } from './alias-routing-pricing'
import { ContextRangeFields } from './alias-context-range-fields'
import { RoutingValueInput } from './alias-routing-value-input'
import {
  getModeLabel,
  getPriceSummary,
  type ModelPricingSnapshot,
} from './model-pricing-snapshots'

type AliasRoutingTabProps = {
  detail: {
    alias: string
    visible_groups: string[]
    layers: AliasRouteLayerDetail[]
  }
  channels: Channel[]
  groups: string[]
  pricingSnapshot: ModelPricingSnapshot
  pricingOverrides: Array<{
    layer: AliasRouteLayerDetail
    member: AliasRouteMemberDetail
  }>
  rangeErrors: Map<number, string>
  onOpenPricingEditor: () => void
  onAddOverride: () => void
  onEditMemberPricing: (layerId: number, member: AliasRouteMemberDetail) => void
  onClearMemberPricing: (layerId: number, memberId: number) => void
  onToggleGroup: (group: string) => void
  onUpdateLayer: (
    layerId: number,
    patch: Partial<AliasRouteLayerDetail>,
  ) => void
  onRemoveLayer: (layerId: number) => void
  onUpdateMember: (
    layerId: number,
    memberId: number,
    patch: Partial<AliasRouteMemberDetail>,
  ) => void
  onRemoveMember: (layerId: number, memberId: number) => void
  onAddMember: (layerId: number, draft: MemberDraft) => void
  onAddLayer: (kind: 'all' | 'range') => void
}

/**
 * Mapping tab of the alias dialog: alias-level pricing summary, per-member
 * pricing overrides, group visibility and the layer/member editor. Presentational
 * apart from the per-layer add-member draft, which is local UI state.
 */
export function AliasRoutingTab({
  detail,
  channels,
  groups,
  pricingSnapshot,
  pricingOverrides,
  rangeErrors,
  onOpenPricingEditor,
  onAddOverride,
  onEditMemberPricing,
  onClearMemberPricing,
  onToggleGroup,
  onUpdateLayer,
  onRemoveLayer,
  onUpdateMember,
  onRemoveMember,
  onAddMember,
  onAddLayer,
}: AliasRoutingTabProps) {
  const { t } = useTranslation()
  const [routeKind, setRouteKind] = useState<'all' | 'range'>('all')
  const [memberDraft, setMemberDraft] = useState<Record<number, MemberDraft>>(
    {},
  )

  const layerLabel = (layer: AliasRouteLayerDetail) =>
    layer.kind === 'all'
      ? t('All contexts')
      : `${layer.context_min ?? 0} – ${layer.context_max ?? '∞'}`

  const visibleLayers = detail.layers
    .filter((layer) => layer.kind === routeKind)
    .sort((a, b) => (a.context_min ?? 0) - (b.context_min ?? 0))

  const setDraft = (layerId: number, next: MemberDraft) =>
    setMemberDraft((previous) => ({ ...previous, [layerId]: next }))

  const submitMember = (layerId: number) => {
    const draft = memberDraft[layerId]
    if (!draft?.channelId || !draft.model.trim()) return
    onAddMember(layerId, draft)
    setDraft(layerId, { channelId: '', model: '' })
  }

  return (
    <>
      <div className='flex flex-wrap items-center justify-between gap-2 rounded-lg border p-3'>
        <div className='min-w-0'>
          <div className='text-sm font-semibold'>{t('Alias pricing')}</div>
          <div className='mt-1 flex flex-wrap items-center gap-2'>
            <Badge variant='secondary'>
              {t(getModeLabel(pricingSnapshot.billingMode))}
            </Badge>
            <span className='text-muted-foreground text-xs'>
              {getPriceSummary(pricingSnapshot, t)}
            </span>
          </div>
        </div>
        <Button
          type='button'
          size='sm'
          variant='outline'
          onClick={onOpenPricingEditor}
        >
          {t('Pricing')}
        </Button>
      </div>

      <section className='space-y-3 rounded-lg border p-3'>
        <h3 className='text-sm font-semibold'>{t('Pricing overrides')}</h3>
        <div className='space-y-2'>
          {pricingOverrides.length === 0 ? (
            <p className='text-muted-foreground text-xs'>
              {t('No pricing overrides yet.')}
            </p>
          ) : (
            pricingOverrides.map(({ layer, member }) => (
              <div
                key={member.id}
                className='flex flex-wrap items-center gap-2 rounded-lg border p-2'
              >
                <div className='min-w-0 flex-1'>
                  <div className='truncate text-sm max-sm:whitespace-normal max-sm:break-words'>
                    {member.channel_name} → {member.upstream_model}
                  </div>
                  <div className='text-muted-foreground text-xs'>
                    {layerLabel(layer)} ·{' '}
                    {t(
                      getModeLabel(
                        toMemberPricingSnapshot(member, pricingSnapshot)
                          .billingMode,
                      ),
                    )}{' '}
                    ·{' '}
                    {getPriceSummary(
                      toMemberPricingSnapshot(member, pricingSnapshot),
                      t,
                    )}
                  </div>
                </div>
                <Button
                  type='button'
                  size='sm'
                  variant='secondary'
                  onClick={() => onEditMemberPricing(layer.id, member)}
                >
                  {t('Pricing')}
                </Button>
                <Button
                  type='button'
                  variant='ghost'
                  size='icon-sm'
                  aria-label={t('Delete')}
                  onClick={() => onClearMemberPricing(layer.id, member.id)}
                >
                  <Trash2 className='size-4' />
                </Button>
              </div>
            ))
          )}
          <Button
            type='button'
            variant='outline'
            className='w-full'
            onClick={onAddOverride}
          >
            <Plus className='size-4' />
            {t('Add pricing override')}
          </Button>
        </div>
      </section>

      <div className='flex flex-wrap items-center gap-2'>
        <span className='text-sm font-semibold'>{t('Groups')}</span>
        {groups.map((group) => (
          <Button
            key={group}
            type='button'
            size='sm'
            variant={
              detail.visible_groups.includes(group) ? 'default' : 'outline'
            }
            aria-pressed={detail.visible_groups.includes(group)}
            onClick={() => onToggleGroup(group)}
          >
            {group}
          </Button>
        ))}
      </div>

      <div className='flex flex-wrap items-center gap-2'>
        <span className='text-sm font-semibold'>{t('Mapping')}</span>
        <Tabs
          value={routeKind}
          onValueChange={(value) => setRouteKind(value as 'all' | 'range')}
        >
          <TabsList>
            <TabsTrigger value='all'>{t('All contexts')}</TabsTrigger>
            <TabsTrigger value='range'>{t('Context')}</TabsTrigger>
          </TabsList>
        </Tabs>
      </div>

      <section className='space-y-4'>
        <div className='space-y-4'>
          {visibleLayers.length === 0 && (
            <div className='text-muted-foreground rounded-lg border border-dashed p-6 text-center text-sm'>
              {t('No matching results')}
            </div>
          )}
          {visibleLayers.map((layer) => {
            const sortedMembers = [...layer.members].sort(
              (a, b) =>
                b.effective_priority - a.effective_priority ||
                b.effective_weight - a.effective_weight,
            )
            const draft = memberDraft[layer.id] ?? { channelId: '', model: '' }
            const channelModelOptions = (
              channels.find((channel) => channel.id === Number(draft.channelId))
                ?.models || ''
            )
            return (
              <section key={layer.id} className='rounded-lg border p-3'>
                <div className='flex flex-wrap items-center gap-2'>
                  {layer.kind === 'range' && (
                    <>
                      <ContextRangeFields
                        min={layer.context_min}
                        max={layer.context_max}
                        ariaMin={t('Context lower bound')}
                        ariaMax={t('Context upper bound')}
                        onCommit={(min, max) =>
                          onUpdateLayer(layer.id, {
                            context_min: min,
                            context_max: max,
                          })
                        }
                      />
                      <Button
                        type='button'
                        variant='ghost'
                        size='icon-sm'
                        aria-label={t('Delete')}
                        onClick={() => onRemoveLayer(layer.id)}
                      >
                        <Trash2 className='size-4' />
                      </Button>
                    </>
                  )}
                  <Badge variant='outline'>
                    {t('Routes')}:{' '}
                    {layer.members.filter((member) => member.enabled).length}/
                    {layer.members.length}
                  </Badge>
                </div>
                {rangeErrors.get(layer.id) && (
                  <p className='text-destructive mt-1 text-xs'>
                    {rangeErrors.get(layer.id)}
                  </p>
                )}

                <div className='mt-2 divide-y divide-border/60'>
                  {sortedMembers.map((member) => (
                    <div
                      key={member.id}
                      className='flex flex-col gap-y-2 px-2 py-2 border-b border-border/50'
                    >
                      {/* Row 1: Channel + Upstream Model */}
                      <div className='flex items-center gap-2 min-w-0'>
                        {(() => {
                          const memberChannel = channels.find(
                            (c) => c.id === member.channel_id
                          )
                          const modelOptions = memberChannel
                            ? memberChannel.models
                                .split(',')
                                .map((model) => model.trim())
                                .filter(Boolean)
                                .map((model) => ({ value: model, label: model }))
                            : []
                          return (
                            <>
                              <div className='w-40 shrink-0 sm:w-48'>
                                <ComboboxInput
                                  options={channels.map((channel) => ({
                                    value: String(channel.id),
                                    label: channel.name,
                                    description: `#${channel.id} · ${
                                      channel.status === 1 ? t('Enabled') : t('Disabled')
                                    }`,
                                  }))}
                                  value={String(member.channel_id)}
                                  onValueChange={(value) => {
                                    const selected = channels.find(
                                      (c) => String(c.id) === value
                                    )
                                    if (!selected) return
                                    onUpdateMember(layer.id, member.id, {
                                      channel_id: selected.id,
                                      channel_name: selected.name,
                                      upstream_model: '',
                                    })
                                  }}
                                  placeholder={t('Select a channel')}
                                  emptyText={t('No matching results')}
                                  className='h-8'
                                />
                              </div>
                              <div className='w-40 shrink-0 sm:w-52 flex-1 min-w-0'>
                                <ComboboxInput
                                  options={modelOptions}
                                  value={member.upstream_model}
                                  onValueChange={(value) =>
                                    onUpdateMember(layer.id, member.id, {
                                      upstream_model: value,
                                    })
                                  }
                                  allowCustomValue
                                  placeholder={t('Upstream model')}
                                  emptyText={t('No matching results')}
                                  className='h-8'
                                />
                              </div>
                            </>
                          )
                        })()}
                      </div>
                      {/* Row 2: Priority + Weight + Delete button */}
                      <div className='flex items-center gap-2 w-full'>
                        <div className='flex items-center gap-2'>
                          <label className='text-muted-foreground flex items-center gap-1.5 text-xs'>
                            {t('Priority')}
                            <RoutingValueInput
                              value={member.priority}
                              fallback={member.channel_priority}
                              ariaLabel={t('Priority')}
                              max={1_000_000}
                              onCommit={(value) =>
                                onUpdateMember(layer.id, member.id, {
                                  priority: value,
                                  effective_priority:
                                    value ?? member.channel_priority,
                                })
                              }
                            />
                          </label>
                          <label className='text-muted-foreground flex items-center gap-1.5 text-xs'>
                            {t('Weight')}
                            <RoutingValueInput
                              value={member.weight}
                              fallback={member.channel_weight}
                              ariaLabel={t('Weight')}
                              max={1_000_000}
                              onCommit={(value) =>
                                onUpdateMember(layer.id, member.id, {
                                  weight: value,
                                  effective_weight: value ?? member.channel_weight,
                                })
                              }
                            />
                          </label>
                        </div>
                        <Button
                          type='button'
                          variant='ghost'
                          size='icon-sm'
                          aria-label={t('Delete')}
                          onClick={() => onRemoveMember(layer.id, member.id)}
                        >
                          <Trash2 className='size-4' />
                        </Button>
                      </div>
                    </div>
                  ))}
                </div>
                <div className='mt-2 flex flex-wrap items-center gap-2 border-t border-dashed pt-3'>
                  <div className='w-36 shrink-0 max-sm:w-auto max-sm:min-w-0 max-sm:flex-1 sm:w-44'>
                    <ComboboxInput
                      options={channels.map((channel) => ({
                        value: String(channel.id),
                        label: `#${channel.id} ${channel.name}`,
                        description: `${channel.models.split(',').filter((model) => model.trim()).length} ${t('Models')} · ${channel.status === 1 ? t('Enabled') : t('Disabled')} · ${t('Priority')} ${channel.priority ?? 0} · ${t('Weight')} ${channel.weight ?? 100}`,
                      }))}
                      value={draft.channelId}
                      onValueChange={(value) =>
                        setDraft(layer.id, { channelId: value, model: '' })
                      }
                      placeholder={t('Select a channel')}
                      emptyText={t('No matching results')}
                      className='h-8'
                    />
                  </div>
                  <div className='w-36 shrink-0 max-sm:w-auto max-sm:min-w-0 max-sm:flex-1 sm:w-52'>
                    <ComboboxInput
                      options={channelModelOptions
                        .split(',')
                        .map((model) => model.trim())
                        .filter(Boolean)
                        .map((model) => ({ value: model, label: model }))}
                      value={draft.model}
                      onValueChange={(value) =>
                        setDraft(layer.id, {
                          channelId: draft.channelId,
                          model: value,
                        })
                      }
                      allowCustomValue
                      placeholder={t('Upstream model')}
                      emptyText={t('No matching results')}
                      className='h-8'
                    />
                  </div>
                  <Button
                    type='button'
                    size='sm'
                    variant='outline'
                    className='shrink-0'
                    disabled={!draft.channelId || !draft.model.trim()}
                    onClick={() => submitMember(layer.id)}
                  >
                    <Plus className='size-3.5' />
                    <span className='hidden sm:inline'>{t('Add model')}</span>
                    <span className='sr-only sm:hidden'>{t('Add model')}</span>
                  </Button>
                </div>
              </section>
            )
          })}
          {routeKind === 'range' && (
            <Button
              type='button'
              variant='outline'
              onClick={() => onAddLayer('range')}
            >
              <Plus className='size-4' />
              {t('Context')}
            </Button>
          )}
          {routeKind === 'all' &&
            !detail.layers.some((layer) => layer.kind === 'all') && (
              <Button
                type='button'
                variant='outline'
                onClick={() => onAddLayer('all')}
              >
                <Plus className='size-4' />
                {t('Add route')}
              </Button>
            )}
        </div>
      </section>
    </>
  )
}
