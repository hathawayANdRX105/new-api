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
import { useTranslation } from 'react-i18next'

import { ConfirmDialog } from '@/components/confirm-dialog'
import { Button } from '@/components/ui/button'
import {
  Dialog,
  DialogContent,
  DialogHeader,
  DialogTitle,
} from '@/components/ui/dialog'
import { Tabs, TabsList, TabsTrigger } from '@/components/ui/tabs'
import { getChannels } from '@/features/channels/api'
import type { Channel } from '@/features/channels/types'
import { getVendors } from '@/features/models/api'
import type { Vendor } from '@/features/models/types'
import { getGroups } from '@/features/users/api'
import { useSystemOptions } from '../hooks/use-system-options'
import { useUpdateOption } from '../hooks/use-update-option'

import {
  AliasStatusDisabled,
  AliasStatusEnabled,
  deleteAliasRoute,
  getAliasRoute,
  getAliasRouteMeta,
  saveAliasRoute,
  saveAliasRouteMeta,
  type AliasRouteConfig,
  type AliasRouteDetail,
  type AliasRouteLayerDetail,
  type AliasRouteMemberDetail,
} from './api-alias-routes'
import { AliasBasicTab } from './alias-basic-tab'
import { AliasRouteMemberDialog } from './alias-route-member-dialog'
import {
  EMPTY_ALIAS_META,
  toAliasMetaDraft,
  toAliasMetaInput,
  type AliasMetaDraft,
} from './alias-route-meta'
import { AliasPricingEditorDialog } from './alias-pricing-editor-dialog'
import { AliasPricingOverridePicker } from './alias-pricing-override-picker'
import { AliasRoutingTab } from './alias-routing-tab'
import type { MemberDraft } from './alias-routing-pricing'
import {
  buildAliasPricingUpdates,
  readAliasPricingData,
} from './alias-pricing-options'
import type { ModelRatioData } from './model-pricing-core'
import type { ModelPricingEditorPanelHandle } from './model-pricing-sheet'
import type { ModelPricingSnapshot } from './model-pricing-snapshots'

type AliasRouteDialogProps = {
  open: boolean
  onOpenChange: (open: boolean) => void
  alias: string | null
  onSaved: () => void
}

type MemberEditorState = {
  layerId: number
  member: AliasRouteMemberDetail
}

function toConfig(detail: AliasRouteDetail): AliasRouteConfig {
  return {
    alias: detail.alias,
    visible_groups: detail.visible_groups,
    status: detail.status,
    layers: detail.layers.map((layer) => ({
      id: layer.id,
      kind: layer.kind,
      context_min: layer.context_min,
      context_max: layer.context_max,
      enabled: layer.enabled,
      sort_order: layer.sort_order,
      members: layer.members.map((member) => ({
        id: member.id,
        channel_id: member.channel_id,
        key_index: member.key_index,
        upstream_model: member.upstream_model,
        priority: member.priority,
        weight: member.weight,
        enabled: member.enabled,
        sort_order: member.sort_order,
        pricing: member.pricing
          ? {
              billing_mode: member.pricing.billing_mode,
              price: member.pricing.price,
              ratio: member.pricing.ratio,
              completion_ratio: member.pricing.completion_ratio,
              cache_ratio: member.pricing.cache_ratio,
              create_cache_ratio: member.pricing.create_cache_ratio,
              image_ratio: member.pricing.image_ratio,
              audio_ratio: member.pricing.audio_ratio,
              audio_completion_ratio: member.pricing.audio_completion_ratio,
              billing_expr: member.pricing.billing_expr,
              billing_context_tier: member.pricing.billing_context_tier,
              billing_context_tier_per_call:
                member.pricing.billing_context_tier_per_call,
            }
          : null,
      })),
    })),
  }
}

/**
 * Alias editor shell: loads the alias, channels, groups, vendors and metadata,
 * owns the mutable draft, and saves routing config + metadata + pricing. The
 * tab bodies and the nested dialogs live in their own components.
 */
export function AliasRouteDialog({
  open,
  onOpenChange,
  alias,
  onSaved,
}: AliasRouteDialogProps) {
  const { t } = useTranslation()
  const [detail, setDetail] = useState<AliasRouteDetail | null>(null)
  const [channels, setChannels] = useState<Channel[]>([])
  const [groups, setGroups] = useState<string[]>([])
  const [vendors, setVendors] = useState<Vendor[]>([])
  const [meta, setMeta] = useState<AliasMetaDraft>(EMPTY_ALIAS_META)
  const metaTags = useMemo(
    () =>
      meta.tags
        .split(',')
        .map((tag) => tag.trim())
        .filter(Boolean),
    [meta.tags],
  )
  const [loading, setLoading] = useState(false)
  const [saving, setSaving] = useState(false)
  const [deleting, setDeleting] = useState(false)
  const [deleteConfirmOpen, setDeleteConfirmOpen] = useState(false)
  const [memberEditor, setMemberEditor] = useState<MemberEditorState | null>(
    null,
  )
  const [tab, setTab] = useState<'basic' | 'routing'>('basic')
  const [overridePickerOpen, setOverridePickerOpen] = useState(false)
  const [pricingEditorOpen, setPricingEditorOpen] = useState(false)
  const [aliasPricingDraft, setAliasPricingDraft] =
    useState<ModelRatioData | null>(null)
  const pricingRef = useRef<ModelPricingEditorPanelHandle>(null)
  const systemOptionsQuery = useSystemOptions()
  const updateOption = useUpdateOption({ silent: true })
  const pricingOptions = systemOptionsQuery.data?.data ?? []
  const aliasPricingData = useMemo(
    () =>
      aliasPricingDraft ??
      (detail
        ? readAliasPricingData(pricingOptions, detail.alias)
        : { name: alias || '' }),
    [aliasPricingDraft, detail, pricingOptions, alias],
  )
  const pricingSnapshot = useMemo<ModelPricingSnapshot>(() => {
    const base = detail?.base_pricing
    return {
      name: aliasPricingData.name,
      price:
        aliasPricingData.price ||
        (base?.quota_type === 1 ? String(base.model_price) : ''),
      ratio:
        aliasPricingData.ratio ||
        (base && base.quota_type !== 1 ? String(base.model_ratio) : ''),
      cacheRatio: aliasPricingData.cacheRatio,
      createCacheRatio: aliasPricingData.createCacheRatio,
      completionRatio:
        aliasPricingData.completionRatio ||
        (base ? String(base.completion_ratio) : ''),
      imageRatio: aliasPricingData.imageRatio,
      audioRatio: aliasPricingData.audioRatio,
      audioCompletionRatio: aliasPricingData.audioCompletionRatio,
      billingMode:
        aliasPricingData.billingMode ||
        base?.billing_mode ||
        (base?.quota_type === 1 ? 'per-request' : 'per-token'),
      billingExpr: aliasPricingData.billingExpr || base?.billing_expr,
      billingContextTier: aliasPricingData.billingContextTier,
      billingContextTierPerCall: aliasPricingData.billingContextTierPerCall,
      hasConflict: false,
    }
  }, [aliasPricingData, detail])

  const pricingOverrides = useMemo(() => {
    if (!detail) return []
    return detail.layers.flatMap((layer) =>
      layer.members
        .filter((member) => member.pricing)
        .map((member) => ({ layer, member })),
    )
  }, [detail])

  const overrideCandidates = useMemo(() => {
    if (!detail) return []
    return detail.layers.flatMap((layer) =>
      layer.members
        .filter((member) => !member.pricing)
        .map((member) => ({ layer, member })),
    )
  }, [detail])

  const layerLabel = (layer: AliasRouteLayerDetail) =>
    layer.kind === 'all'
      ? t('All contexts')
      : `${layer.context_min ?? 0} – ${layer.context_max ?? '∞'}`

  const rangeErrors = useMemo(() => {
    const errors = new Map<number, string>()
    if (!detail) return errors
    const ranges = detail.layers.filter((layer) => layer.kind === 'range')
    for (const layer of ranges) {
      const min = layer.context_min ?? 0
      const max = layer.context_max ?? Number.POSITIVE_INFINITY
      if (max <= min) {
        errors.set(layer.id, t('Upper bound must be greater than lower bound'))
        continue
      }
      for (const other of ranges) {
        if (other.id === layer.id) continue
        const otherMin = other.context_min ?? 0
        const otherMax = other.context_max ?? Number.POSITIVE_INFINITY
        if (min < otherMax && otherMin < max) {
          errors.set(layer.id, t('Context intervals overlap'))
          break
        }
      }
    }
    return errors
  }, [detail, t])

  useEffect(() => {
    if (!open || !alias) return
    let cancelled = false
    setLoading(true)
    setDetail(null)
    setAliasPricingDraft(null)
    Promise.all([
      getAliasRoute(alias),
      getChannels({ p: 1, page_size: 1000 }),
      getGroups(),
      getAliasRouteMeta(alias),
      getVendors({ page_size: 1000 }),
    ])
      .then(
        ([
          routeDetail,
          channelResponse,
          groupResponse,
          metaResponse,
          vendorResponse,
        ]) => {
          if (cancelled) return
          setDetail(
            routeDetail.layers.some((layer) => layer.kind === 'range')
              ? routeDetail
              : {
                  ...routeDetail,
                  layers: [
                    ...routeDetail.layers,
                    {
                      id: -Date.now(),
                      alias: routeDetail.alias,
                      kind: 'range',
                      context_min: 0,
                      context_max: null,
                      enabled: true,
                      sort_order: routeDetail.layers.length,
                      members: [],
                    },
                  ],
                },
          )
          setChannels(channelResponse.data?.items ?? [])
          setGroups(groupResponse.data ?? [])
          setMeta(toAliasMetaDraft(metaResponse, routeDetail.status))
          setVendors(vendorResponse.data?.items ?? [])
        },
      )
      .finally(() => {
        if (!cancelled) setLoading(false)
      })
    return () => {
      cancelled = true
    }
  }, [open, alias])

  const updateLayer = (
    layerId: number,
    patch: Partial<AliasRouteLayerDetail>,
  ) => {
    setDetail((previous) =>
      previous
        ? {
            ...previous,
            layers: previous.layers.map((layer) =>
              layer.id === layerId ? { ...layer, ...patch } : layer,
            ),
          }
        : previous,
    )
  }

  const addLayer = (kind: 'all' | 'range') => {
    if (!detail) return
    const layer: AliasRouteLayerDetail = {
      id: -Date.now(),
      alias: detail.alias,
      kind,
      context_min: kind === 'all' ? null : 0,
      context_max: null,
      enabled: true,
      sort_order: detail.layers.length,
      members: [],
    }
    setDetail({ ...detail, layers: [...detail.layers, layer] })
  }

  const removeLayer = (layerId: number) => {
    setDetail((previous) =>
      previous
        ? {
            ...previous,
            layers: previous.layers.filter((layer) => layer.id !== layerId),
          }
        : previous,
    )
  }

  const addMember = (layerId: number, draft: MemberDraft) => {
    if (!detail) return
    if (!draft.channelId || !draft.model.trim()) return
    const channel = channels.find((item) => item.id === Number(draft.channelId))
    if (!channel) return
    const member: AliasRouteMemberDetail = {
      id: -Date.now(),
      layer_id: layerId,
      channel_id: channel.id,
      channel_name: channel.name,
      key_index: 0,
      upstream_model: draft.model.trim(),
      priority: 100,
      weight: 100,
      enabled: true,
      sort_order: 0,
      pricing: null,
      channel_status: channel.status,
      channel_priority: channel.priority ?? 100,
      channel_weight: channel.weight ?? 100,
      effective_priority: 100,
      effective_weight: 100,
    }
    setDetail({
      ...detail,
      layers: detail.layers.map((layer) =>
        layer.id === layerId
          ? { ...layer, members: [...layer.members, member] }
          : layer,
      ),
    })
  }

  const removeMember = (layerId: number, memberId: number) => {
    setDetail((previous) =>
      previous
        ? {
            ...previous,
            layers: previous.layers.map((layer) =>
              layer.id === layerId
                ? {
                    ...layer,
                    members: layer.members.filter(
                      (member) => member.id !== memberId,
                    ),
                  }
                : layer,
            ),
          }
        : previous,
    )
  }

  const updateMember = (
    layerId: number,
    memberId: number,
    patch: Partial<AliasRouteMemberDetail>,
  ) => {
    setDetail((previous) =>
      previous
        ? {
            ...previous,
            layers: previous.layers.map((layer) =>
              layer.id === layerId
                ? {
                    ...layer,
                    members: layer.members.map((item) =>
                      item.id === memberId ? { ...item, ...patch } : item,
                    ),
                  }
                : layer,
            ),
          }
        : previous,
    )
  }

  const toggleGroup = (group: string) => {
    setDetail((previous) => {
      if (!previous) return previous
      const selected = previous.visible_groups.includes(group)
      return {
        ...previous,
        visible_groups: selected
          ? previous.visible_groups.filter((item) => item !== group)
          : [...previous.visible_groups, group],
      }
    })
  }

  const commitPricingDraft = async () => {
    const data = await pricingRef.current?.commitDraft()
    if (!data) return
    setAliasPricingDraft(data)
    setPricingEditorOpen(false)
  }

  const save = async () => {
    if (!detail) return
    setSaving(true)
    try {
      const pricingData = aliasPricingData
      await saveAliasRoute(toConfig(detail))
      await saveAliasRouteMeta(detail.alias, toAliasMetaInput(meta))
      for (const update of buildAliasPricingUpdates(
        pricingOptions,
        pricingData,
      )) {
        await updateOption.mutateAsync(update)
      }
      await systemOptionsQuery.refetch()
      onSaved()
      onOpenChange(false)
    } finally {
      setSaving(false)
    }
  }

  const remove = async () => {
    if (!detail) return
    setDeleting(true)
    try {
      await deleteAliasRoute(detail.alias)
      setDeleteConfirmOpen(false)
      onSaved()
      onOpenChange(false)
    } catch {
      // The HTTP client already toasts the backend message; keep the dialog
      // open so the alias can be retried or copied.
    } finally {
      setDeleting(false)
    }
  }

  const renderDialogBody = () => {
    if (loading) {
      return (
        <div className='text-muted-foreground py-10 text-center text-sm'>
          {t('Loading')}…
        </div>
      )
    }
    if (detail === null) return null
    return (
      <div className='space-y-6 py-2'>
        {tab === 'basic' && (
          <AliasBasicTab
            alias={detail.alias}
            meta={meta}
            metaTags={metaTags}
            vendors={vendors}
            onChange={(patch) => {
              setMeta((previous) => ({ ...previous, ...patch }))
              // The status switch is the alias's plaza visibility: it belongs
              // to the alias profile, not to the models metadata row, so mirror
              // it into the route draft that saveAliasRoute persists.
              if (patch.enabled !== undefined) {
                const status = patch.enabled
                  ? AliasStatusEnabled
                  : AliasStatusDisabled
                setDetail((previous) =>
                  previous ? { ...previous, status } : previous
                )
              }
            }}
          />
        )}
        {tab === 'routing' && (
          <AliasRoutingTab
            detail={detail}
            channels={channels}
            groups={groups}
            pricingSnapshot={pricingSnapshot}
            pricingOverrides={pricingOverrides}
            rangeErrors={rangeErrors}
            onOpenPricingEditor={() => setPricingEditorOpen(true)}
            onAddOverride={() => setOverridePickerOpen(true)}
            onEditMemberPricing={(layerId, member) =>
              setMemberEditor({ layerId, member })
            }
            onClearMemberPricing={(layerId, memberId) =>
              updateMember(layerId, memberId, { pricing: null })
            }
            onToggleGroup={toggleGroup}
            onUpdateLayer={updateLayer}
            onRemoveLayer={removeLayer}
            onUpdateMember={updateMember}
            onRemoveMember={removeMember}
            onAddMember={addMember}
            onAddLayer={addLayer}
          />
        )}
      </div>
    )
  }

  return (
    <>
      <Dialog open={open} onOpenChange={onOpenChange}>
        <DialogContent
          showCloseButton={false}
          headerActions={
            <>
              <Button
                type='button'
                variant='outline'
                onClick={() => onOpenChange(false)}
              >
                {t('Cancel')}
              </Button>
              <Button
                type='button'
                variant='destructive'
                onClick={() => setDeleteConfirmOpen(true)}
                disabled={deleting || !detail}
              >
                {t('Delete')}
              </Button>
              <Button
                type='button'
                onClick={() => void save()}
                disabled={saving || !detail}
              >
                {t('Save')}
              </Button>
            </>
          }
          className='flex max-h-[92dvh] flex-col gap-4 overflow-hidden rounded-lg max-sm:max-h-dvh max-sm:rounded-none sm:max-w-6xl'
        >
          <DialogHeader className='flex-row flex-wrap items-center gap-x-4 gap-y-2 pr-56 max-sm:min-w-0 max-sm:flex-col max-sm:items-stretch max-sm:gap-2 max-sm:pr-0'>
            <DialogTitle className='max-sm:min-w-0 max-sm:max-w-[calc(100vw_-_8.5rem)] max-sm:truncate'>
              {alias || t('Alias')}
            </DialogTitle>
            <Tabs
              value={tab}
              onValueChange={(value) => setTab(value as typeof tab)}
            >
              <TabsList className='max-sm:max-w-[calc(100vw_-_4rem)] max-sm:overflow-x-auto max-sm:no-scrollbar'>
                <TabsTrigger value='basic'>
                  {t('Basic Information')}
                </TabsTrigger>
                <TabsTrigger value='routing'>{t('Mapping')}</TabsTrigger>
              </TabsList>
            </Tabs>
          </DialogHeader>
          <div className='min-h-0 flex-1 overflow-y-auto overscroll-contain'>
            {renderDialogBody()}
          </div>
        </DialogContent>
      </Dialog>

      <AliasRouteMemberDialog
        open={Boolean(memberEditor)}
        onOpenChange={(nextOpen) => {
          if (!nextOpen) setMemberEditor(null)
        }}
        member={memberEditor?.member ?? null}
        basePricing={detail?.base_pricing}
        onSave={(pricing) => {
          if (memberEditor) {
            updateMember(memberEditor.layerId, memberEditor.member.id, {
              pricing,
            })
          }
        }}
      />

      <AliasPricingOverridePicker
        open={overridePickerOpen}
        onOpenChange={setOverridePickerOpen}
        candidates={overrideCandidates}
        layerLabel={layerLabel}
        onPick={(layerId, member) => setMemberEditor({ layerId, member })}
      />

      <AliasPricingEditorDialog
        open={pricingEditorOpen}
        onOpenChange={setPricingEditorOpen}
        alias={detail?.alias ?? ''}
        editData={aliasPricingData}
        panelRef={pricingRef}
        onCommit={() => void commitPricingDraft()}
      />

      <ConfirmDialog
        open={deleteConfirmOpen}
        onOpenChange={setDeleteConfirmOpen}
        title={t('Delete Alias')}
        desc={t(
          'Are you sure you want to delete alias "{{name}}"? This action cannot be undone.',
          { name: detail?.alias ?? '' },
        )}
        confirmText={t('Delete')}
        destructive
        isLoading={deleting}
        handleConfirm={() => void remove()}
      />
    </>
  )
}
