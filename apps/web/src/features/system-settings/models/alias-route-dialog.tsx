import { useEffect, useMemo, useRef, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Plus, Trash2 } from 'lucide-react'

import { IconPicker } from '@/components/icon-picker'
import { JsonEditor } from '@/components/json-editor'
import { TagInput } from '@/components/tag-input'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { ComboboxInput } from '@/components/ui/combobox-input'
import {
  Dialog,
  DialogContent,
  DialogHeader,
  DialogTitle,
} from '@/components/ui/dialog'
import {
  Select,
  SelectContent,
  SelectGroup,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from '@/components/ui/select'
import { Switch } from '@/components/ui/switch'
import { Input } from '@/components/ui/input'
import { Textarea } from '@/components/ui/textarea'
import { Tabs, TabsList, TabsTrigger } from '@/components/ui/tabs'
import { getChannels } from '@/features/channels/api'
import type { Channel } from '@/features/channels/types'
import { getVendors } from '@/features/models/api'
import type { Vendor } from '@/features/models/types'
import { ENDPOINT_TEMPLATES } from '@/features/models/constants'
import { getGroups } from '@/features/users/api'
import { useSystemOptions } from '../hooks/use-system-options'
import { useUpdateOption } from '../hooks/use-update-option'

import {
  getAliasRoute,
  getAliasRouteMeta,
  saveAliasRoute,
  saveAliasRouteMeta,
  type AliasRouteConfig,
  type AliasRouteDetail,
  type AliasRouteLayerDetail,
  type AliasRouteMemberDetail,
  type AliasRouteMetaInput,
} from './api-alias-routes'
import { AliasRouteMemberDialog } from './alias-route-member-dialog'
import {
  buildAliasPricingUpdates,
  readAliasPricingData,
} from './alias-pricing-options'
import {
  ModelPricingEditorPanel,
  type ModelPricingEditorPanelHandle,
} from './model-pricing-sheet'
import {
  getModeLabel,
  getPriceSummary,
  type ModelPricingSnapshot,
} from './model-pricing-snapshots'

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

type MemberDraft = {
  channelId: string
  model: string
}

type MetaDraft = {
  description: string
  icon: string
  tags: string
  vendorId: string
  endpoints: string
  enabled: boolean
}

const EMPTY_META: MetaDraft = {
  description: '',
  icon: '',
  tags: '',
  vendorId: '0',
  endpoints: '',
  enabled: true,
}

function toMetaDraft(meta: AliasRouteMetaInput | null): MetaDraft {
  if (!meta) return EMPTY_META
  return {
    description: meta.description ?? '',
    icon: meta.icon ?? '',
    tags: meta.tags ?? '',
    vendorId: String(meta.vendor_id ?? 0),
    endpoints: meta.endpoints ?? '',
    enabled: meta.status === 1,
  }
}

function toMetaInput(meta: MetaDraft): AliasRouteMetaInput {
  return {
    description: meta.description.trim(),
    icon: meta.icon.trim(),
    tags: meta.tags.trim(),
    vendor_id: Number(meta.vendorId) || 0,
    endpoints: meta.endpoints.trim(),
    status: meta.enabled ? 1 : 0,
  }
}

function ContextRangeFields({
  min,
  max,
  ariaMin,
  ariaMax,
  onCommit,
}: {
  min: number | null
  max: number | null
  ariaMin: string
  ariaMax: string
  onCommit: (min: number, max: number | null) => void
}) {
  const [draftMin, setDraftMin] = useState(min == null ? '' : String(min))
  const [draftMax, setDraftMax] = useState(max == null ? '' : String(max))

  useEffect(() => {
    setDraftMin(min == null ? '' : String(min))
    setDraftMax(max == null ? '' : String(max))
  }, [min, max])

  const commit = () => {
    const nextMin = Math.max(0, Number(draftMin) || 0)
    const trimmedMax = draftMax.trim()
    const nextMax = trimmedMax === '' ? null : Math.max(0, Number(trimmedMax) || 0)
    setDraftMin(String(nextMin))
    setDraftMax(nextMax == null ? '' : String(nextMax))
    if (nextMin !== (min ?? 0) || nextMax !== max) onCommit(nextMin, nextMax)
  }

  const commitOnEnter = (event: React.KeyboardEvent<HTMLInputElement>) => {
    if (event.key === 'Enter') event.currentTarget.blur()
  }

  return (
    <>
      <Input
        type='number'
        min={0}
        value={draftMin}
        aria-label={ariaMin}
        onChange={(event) => setDraftMin(event.target.value)}
        onBlur={commit}
        onKeyDown={commitOnEnter}
        className='h-8 w-20 [appearance:textfield] [&::-webkit-inner-spin-button]:appearance-none [&::-webkit-outer-spin-button]:appearance-none'
      />
      <span className='text-muted-foreground text-xs'>–</span>
      <Input
        type='number'
        min={0}
        value={draftMax}
        placeholder='∞'
        aria-label={ariaMax}
        onChange={(event) => setDraftMax(event.target.value)}
        onBlur={commit}
        onKeyDown={commitOnEnter}
        className='h-8 w-20 [appearance:textfield] [&::-webkit-inner-spin-button]:appearance-none [&::-webkit-outer-spin-button]:appearance-none'
      />
    </>
  )
}

function RoutingValueInput({
  value,
  fallback,
  ariaLabel,
  max,
  onCommit,
}: {
  value: number | null
  fallback: number
  ariaLabel: string
  max: number
  onCommit: (value: number | null) => void
}) {
  const [draft, setDraft] = useState(value == null ? '' : String(value))

  useEffect(() => {
    setDraft(value == null ? '' : String(value))
  }, [value])

  const commit = () => {
    const trimmed = draft.trim()
    const next = trimmed === '' ? null : Math.min(max, Math.max(0, Number(trimmed) || 0))
    setDraft(next == null ? '' : String(next))
    onCommit(next)
  }

  return (
    <Input
      type='number'
      min={0}
      max={max}
      value={draft}
      placeholder={String(fallback)}
      aria-label={ariaLabel}
      title={ariaLabel}
      onChange={(event) => setDraft(event.target.value)}
      onBlur={commit}
      onKeyDown={(event) => {
        if (event.key === 'Enter') event.currentTarget.blur()
      }}
      className='h-7 w-16 [appearance:textfield] [&::-webkit-inner-spin-button]:appearance-none [&::-webkit-outer-spin-button]:appearance-none'
    />
  )
}

function toMemberPricingSnapshot(
  member: AliasRouteMemberDetail,
  fallback: ModelPricingSnapshot,
): ModelPricingSnapshot {
  const pricing = member.pricing
  if (!pricing) return fallback
  return {
    name: fallback.name,
    price: pricing.price ? String(pricing.price) : '',
    ratio: pricing.ratio ? String(pricing.ratio) : '',
    cacheRatio: pricing.cache_ratio == null ? '' : String(pricing.cache_ratio),
    createCacheRatio:
      pricing.create_cache_ratio == null ? '' : String(pricing.create_cache_ratio),
    completionRatio: pricing.completion_ratio ? String(pricing.completion_ratio) : '',
    imageRatio: pricing.image_ratio == null ? '' : String(pricing.image_ratio),
    audioRatio: pricing.audio_ratio == null ? '' : String(pricing.audio_ratio),
    audioCompletionRatio:
      pricing.audio_completion_ratio == null ? '' : String(pricing.audio_completion_ratio),
    billingMode: pricing.billing_mode,
    billingExpr: pricing.billing_expr,
    billingContextTier: pricing.billing_context_tier,
    billingContextTierPerCall: pricing.billing_context_tier_per_call,
    hasConflict: false,
  }
}

function toConfig(detail: AliasRouteDetail): AliasRouteConfig {
  return {
    alias: detail.alias,
    visible_groups: detail.visible_groups,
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
              billing_context_tier_per_call: member.pricing.billing_context_tier_per_call,
            }
          : null,
      })),
    })),
  }
}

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
  const [meta, setMeta] = useState<MetaDraft>(EMPTY_META)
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
  const [memberEditor, setMemberEditor] = useState<MemberEditorState | null>(null)
  const [memberDraft, setMemberDraft] = useState<Record<number, MemberDraft>>({})
  const [routeKind, setRouteKind] = useState<'all' | 'range'>('all')
  const [tab, setTab] = useState<'basic' | 'pricing' | 'routing'>('basic')
  const pricingRef = useRef<ModelPricingEditorPanelHandle>(null)
  const systemOptionsQuery = useSystemOptions()
  const updateOption = useUpdateOption()
  const pricingOptions = systemOptionsQuery.data?.data ?? []
  const aliasPricingData = useMemo(
    () =>
      detail
        ? readAliasPricingData(pricingOptions, detail.alias)
        : { name: alias || '' },
    [detail, pricingOptions, alias],
  )
  const pricingSnapshot = useMemo(() => {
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
    Promise.all([
      getAliasRoute(alias),
      getChannels({ p: 1, page_size: 1000 }),
      getGroups(),
      getAliasRouteMeta(alias),
      getVendors({ page_size: 1000 }),
    ])
      .then(([routeDetail, channelResponse, groupResponse, metaResponse, vendorResponse]) => {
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
        setMeta(toMetaDraft(metaResponse))
        setVendors(vendorResponse.data?.items ?? [])
      })
      .finally(() => {
        if (!cancelled) setLoading(false)
      })
    return () => {
      cancelled = true
    }
  }, [open, alias])

  const updateLayer = (layerId: number, patch: Partial<AliasRouteLayerDetail>) => {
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

  const addMemberFromDraft = (layerId: number) => {
    if (!detail) return
    const draft = memberDraft[layerId]
    if (!draft?.channelId || !draft.model.trim()) return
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
        layer.id === layerId ? { ...layer, members: [...layer.members, member] } : layer,
      ),
    })
    setMemberDraft((previous) => ({ ...previous, [layerId]: { channelId: '', model: '' } }))
  }

  const removeMember = (layerId: number, memberId: number) => {
    setDetail((previous) =>
      previous
        ? {
            ...previous,
            layers: previous.layers.map((layer) =>
              layer.id === layerId
                ? { ...layer, members: layer.members.filter((member) => member.id !== memberId) }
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

  const save = async () => {
    if (!detail) return
    setSaving(true)
    try {
      const pricingData = await pricingRef.current?.commitDraft()
      if (!pricingData) return
      await saveAliasRoute(toConfig(detail))
      await saveAliasRouteMeta(detail.alias, toMetaInput(meta))
      for (const update of buildAliasPricingUpdates(pricingOptions, pricingData)) {
        await updateOption.mutateAsync(update)
      }
      await systemOptionsQuery.refetch()
      onSaved()
      onOpenChange(false)
    } finally {
      setSaving(false)
    }
  }

  return (
    <>
      <Dialog open={open} onOpenChange={onOpenChange}>
        <DialogContent
          showCloseButton={false}
          headerActions={
            <>
              <Button type='button' variant='outline' onClick={() => onOpenChange(false)}>
                {t('Cancel')}
              </Button>
              <Button type='button' onClick={() => void save()} disabled={saving || !detail}>
                {t('Save')}
              </Button>
            </>
          }
          className='max-h-[92svh] overflow-x-hidden overflow-y-auto rounded-lg sm:max-w-6xl'
        >
          <DialogHeader className='flex-row flex-wrap items-center gap-4 pr-40'>
            <DialogTitle>{alias || t('Alias')}</DialogTitle>
            <Tabs value={tab} onValueChange={(value) => setTab(value as typeof tab)}>
              <TabsList>
                <TabsTrigger value='basic'>{t('Basic Information')}</TabsTrigger>
                <TabsTrigger value='pricing'>{t('Pricing')}</TabsTrigger>
                <TabsTrigger value='routing'>{t('Routing')}</TabsTrigger>
              </TabsList>
            </Tabs>
          </DialogHeader>

          {loading ? (
            <div className='text-muted-foreground py-10 text-center text-sm'>{t('Loading')}…</div>
          ) : detail ? (
            <div className='space-y-6 py-2'>
              {tab === 'basic' && (
<section className='space-y-4'>
                <h3 className='text-sm font-semibold'>{t('Basic Information')}</h3>

                <label className='block space-y-1.5'>
                  <span className='text-sm font-medium'>{t('Alias')}</span>
                  <Input value={detail.alias} disabled />
                  <span className='text-muted-foreground block text-xs'>
                    {t('The unique identifier for this model')}
                  </span>
                </label>

                <div className='flex items-center justify-between rounded-lg border p-3'>
                  <div>
                    <div className='text-sm font-medium'>{t('Status')}</div>
                    <div className='text-muted-foreground text-xs'>
                      {meta.enabled ? t('Enabled') : t('Disabled')}
                    </div>
                  </div>
                  <Switch
                    checked={meta.enabled}
                    onCheckedChange={(checked) =>
                      setMeta({ ...meta, enabled: checked })
                    }
                  />
                </div>

                <label className='block space-y-1.5'>
                  <span className='text-sm font-medium'>{t('Description')}</span>
                  <Textarea
                    rows={3}
                    placeholder={t('Describe this model...')}
                    value={meta.description}
                    onChange={(event) =>
                      setMeta({ ...meta, description: event.target.value })
                    }
                  />
                </label>

                <div className='space-y-1.5'>
                  <span className='text-sm font-medium'>{t('Icon')}</span>
                  <IconPicker
                    value={meta.icon}
                    onChange={(value) => setMeta({ ...meta, icon: value })}
                  />
                  <p className='text-muted-foreground text-xs'>
                    {t('@lobehub/icons key')}
                  </p>
                </div>

                <div className='space-y-1.5'>
                  <span className='text-sm font-medium'>{t('Vendor')}</span>
                  <Select
                    value={meta.vendorId}
                    items={[
                      { value: '0', label: t('None') },
                      ...vendors.map((vendor) => ({
                        value: String(vendor.id),
                        label: vendor.name,
                      })),
                    ]}
                    onValueChange={(value) =>
                      setMeta({ ...meta, vendorId: String(value) })
                    }
                  >
                    <SelectTrigger className='w-full'>
                      <SelectValue placeholder={t('Select vendor')} />
                    </SelectTrigger>
                    <SelectContent alignItemWithTrigger={false}>
                      <SelectGroup>
                        <SelectItem value='0'>{t('None')}</SelectItem>
                        {vendors.map((vendor) => (
                          <SelectItem key={vendor.id} value={String(vendor.id)}>
                            {vendor.name}
                          </SelectItem>
                        ))}
                      </SelectGroup>
                    </SelectContent>
                  </Select>
                </div>

                <div className='space-y-1.5'>
                  <span className='text-sm font-medium'>{t('Tags')}</span>
                  <TagInput
                    value={metaTags}
                    onChange={(tags) => setMeta({ ...meta, tags: tags.join(',') })}
                    placeholder={t('Add tags...')}
                  />
                  <p className='text-muted-foreground text-xs'>
                    {t('Press Enter or comma to add tags')}
                  </p>
                </div>

                <div className='space-y-2'>
                  <div className='flex items-center justify-between gap-2'>
                    <span className='text-sm font-medium'>{t('Endpoints')}</span>
                    <Select
                      items={Object.keys(ENDPOINT_TEMPLATES).map((key) => ({
                        value: key,
                        label: key,
                      }))}
                      onValueChange={(value) => {
                        if (typeof value !== 'string') return
                        const template = ENDPOINT_TEMPLATES[value]
                        if (!template) return
                        setMeta({
                          ...meta,
                          endpoints: JSON.stringify({ [value]: template }, null, 2),
                        })
                      }}
                    >
                      <SelectTrigger size='sm' className='w-[200px]'>
                        <SelectValue placeholder={t('Load template...')} />
                      </SelectTrigger>
                      <SelectContent alignItemWithTrigger={false}>
                        <SelectGroup>
                          {Object.keys(ENDPOINT_TEMPLATES).map((key) => (
                            <SelectItem key={key} value={key}>
                              {key}
                            </SelectItem>
                          ))}
                        </SelectGroup>
                      </SelectContent>
                    </Select>
                  </div>
                  <JsonEditor
                    value={meta.endpoints || ''}
                    onChange={(value) => setMeta({ ...meta, endpoints: value })}
                    keyPlaceholder='endpoint_type'
                    valuePlaceholder='{"path": "/v1/...", "method": "POST"}'
                    keyLabel={t('Endpoint Type')}
                    valueLabel={t('Configuration')}
                    valueType='any'
                    emptyMessage={t(
                      'No endpoints configured. Switch to JSON mode or add rows to define endpoints.'
                    )}
                  />
                </div>


              </section>
              )}

              <div className={tab === 'pricing' ? 'space-y-3' : 'hidden'}>
                <div className='flex items-center gap-2'>
                  <Badge variant='secondary'>
                    {t(getModeLabel(pricingSnapshot.billingMode))}
                  </Badge>
                  <span className='text-muted-foreground text-xs'>
                    {getPriceSummary(pricingSnapshot, t)}
                  </span>
                </div>
                <ModelPricingEditorPanel
                  ref={pricingRef}
                  editData={aliasPricingData}
                  className='rounded-lg border'
                />
              </div>

              {tab === 'routing' && (
                <>
<div className='flex flex-wrap items-center gap-2'>
                <span className='text-sm font-semibold'>{t('Groups')}</span>
                {groups.map((group) => (
                  <Button
                    key={group}
                    type='button'
                    size='sm'
                    variant={detail.visible_groups.includes(group) ? 'default' : 'outline'}
                    aria-pressed={detail.visible_groups.includes(group)}
                    onClick={() => toggleGroup(group)}
                  >
                    {group}
                  </Button>
                ))}
              </div>
              <div className='flex flex-wrap items-center gap-2'>
                <span className='text-sm font-semibold'>{t('Routing')}</span>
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
                  {detail.layers.filter((layer) => layer.kind === routeKind).length === 0 && (
                    <div className='text-muted-foreground rounded-lg border border-dashed p-6 text-center text-sm'>
                      {t('No matching results')}
                    </div>
                  )}
                  {detail.layers
                    .filter((layer) => layer.kind === routeKind)
                    .sort((a, b) => (a.context_min ?? 0) - (b.context_min ?? 0))
                    .map((layer) => {
                    const sortedMembers = [...layer.members].sort(
                      (a, b) =>
                        b.effective_priority - a.effective_priority ||
                        b.effective_weight - a.effective_weight,
                    )
                    const draft = memberDraft[layer.id] ?? { channelId: '', model: '' }
                    const channelModelOptions = (
                      channels.find((channel) => channel.id === Number(draft.channelId))?.models || ''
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
                                  updateLayer(layer.id, { context_min: min, context_max: max })
                                }
                              />
                              <Button
                                type='button'
                                variant='ghost'
                                size='icon-sm'
                                aria-label={t('Delete')}
                                onClick={() => removeLayer(layer.id)}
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
                          {sortedMembers.map((member) => {
                            const memberSnapshot = toMemberPricingSnapshot(member, pricingSnapshot)
                            return (
                              <div
                                key={member.id}
                                className='flex flex-wrap items-center gap-x-3 gap-y-1.5 px-1 py-2'
                              >
                                <div className='min-w-0 flex-1'>
                                  <div className='truncate text-sm font-medium'>
                                    {member.channel_name} → {member.upstream_model}
                                  </div>
                                  <div className='text-muted-foreground truncate text-xs'>
                                    {t(getModeLabel(memberSnapshot.billingMode))} ·{' '}
                                    {getPriceSummary(memberSnapshot, t)}
                                  </div>
                                </div>
                                <div className='flex shrink-0 items-center gap-2'>
                                  <label className='text-muted-foreground flex items-center gap-1.5 text-xs'>
                                    {t('Priority')}
                                    <RoutingValueInput
                                      value={member.priority}
                                      fallback={member.channel_priority}
                                      ariaLabel={t('Priority')}
                                      max={1_000_000}
                                      onCommit={(value) =>
                                        updateMember(layer.id, member.id, {
                                          priority: value,
                                          effective_priority: value ?? member.channel_priority,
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
                                        updateMember(layer.id, member.id, {
                                          weight: value,
                                          effective_weight: value ?? member.channel_weight,
                                        })
                                      }
                                    />
                                  </label>
                                  <Button
                                    type='button'
                                    size='sm'
                                    variant='secondary'
                                    onClick={() => setMemberEditor({ layerId: layer.id, member })}
                                  >
                                    {t('Pricing')}
                                  </Button>
                                  <Button
                                    type='button'
                                    variant='ghost'
                                    size='icon-sm'
                                    aria-label={t('Delete')}
                                    onClick={() => removeMember(layer.id, member.id)}
                                  >
                                    <Trash2 className='size-4' />
                                  </Button>
                                </div>
                              </div>
                            )
                          })}
                        </div>
                        <div className='mt-2 flex flex-wrap items-center gap-2 border-t border-dashed pt-3'>
                          <div className='w-36 shrink-0 sm:w-44'>
                            <ComboboxInput
                              options={channels.map((channel) => ({
                                value: String(channel.id),
                                label: `#${channel.id} ${channel.name}`,
                                description: `${channel.models.split(',').filter((model) => model.trim()).length} ${t('Models')} · ${channel.status === 1 ? t('Enabled') : t('Disabled')} · ${t('Priority')} ${channel.priority ?? 0} · ${t('Weight')} ${channel.weight ?? 100}`,
                              }))}
                              value={draft.channelId}
                              onValueChange={(value) =>
                                setMemberDraft((previous) => ({
                                  ...previous,
                                  [layer.id]: { channelId: value, model: '' },
                                }))
                              }
                              placeholder={t('Select a channel')}
                              emptyText={t('No matching results')}
                              className='h-8'
                            />
                          </div>
                          <div className='w-36 shrink-0 sm:w-52'>
                            <ComboboxInput
                              options={channelModelOptions
                                .split(',')
                                .map((model) => model.trim())
                                .filter(Boolean)
                                .map((model) => ({ value: model, label: model }))}
                              value={draft.model}
                              onValueChange={(value) =>
                                setMemberDraft((previous) => ({
                                  ...previous,
                                  [layer.id]: { channelId: draft.channelId, model: value },
                                }))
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
                            onClick={() => addMemberFromDraft(layer.id)}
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
                    <Button type='button' variant='outline' onClick={() => addLayer('range')}>
                      <Plus className='size-4' />
                      {t('Context')}
                    </Button>
                  )}
                  {routeKind === 'all' && !detail.layers.some((layer) => layer.kind === 'all') && (
                    <Button type='button' variant='outline' onClick={() => addLayer('all')}>
                      <Plus className='size-4' />
                      {t('Add route')}
                    </Button>
                  )}
                </div>
              </section>
                </>
              )}
            </div>
          ) : null}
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
            updateMember(memberEditor.layerId, memberEditor.member.id, { pricing })
          }
        }}
      />
    </>
  )
}
