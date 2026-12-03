import { api } from '@/lib/api'

export type AliasRoutePricing = {
  billing_mode: string
  price: number
  ratio: number
  completion_ratio: number
  cache_ratio?: number
  create_cache_ratio?: number
  image_ratio?: number
  audio_ratio?: number
  audio_completion_ratio?: number
  billing_expr?: string
  billing_context_tier?: string
  billing_context_tier_per_call?: string
}

export type AliasRouteMember = {
  id?: number
  channel_id: number
  key_index: number
  upstream_model: string
  priority: number | null
  weight: number | null
  enabled: boolean
  sort_order: number
  pricing: AliasRoutePricing | null
}

export type AliasRouteLayer = {
  id?: number
  kind: 'all' | 'range'
  context_min: number | null
  context_max: number | null
  enabled: boolean
  sort_order: number
  members: AliasRouteMember[]
}

/** Alias plaza visibility: the enabled value is what the plaza lists. */
export const AliasStatusEnabled = 1
export const AliasStatusDisabled = 2

export type AliasRouteConfig = {
  alias: string
  visible_groups: string[]
  /** Alias plaza visibility: 1 enabled, 2 disabled. Omit to keep stored value. */
  status?: number
  layers: AliasRouteLayer[]
}

export type AliasRouteSummary = {
  alias: string
  description?: string
  icon?: string
  tags?: string
  status: number
  layer_count: number
  context_layer_count: number
  member_count: number
  enabled_member_count: number
  route_model_count: number
  total_weight: number
  visible_groups: string[]
  channels: Array<{ channel_id: number; channel_name: string }>
  route_models?: Array<{
    channel_id: number
    channel_name: string
    upstream_model: string
  }>
  base_pricing?: {
    model_name: string
    quota_type: number
    model_ratio: number
    model_price: number
    completion_ratio: number
    billing_mode?: string
    billing_expr?: string
  }
}

export type AliasRouteMemberDetail = AliasRouteMember & {
  id: number
  layer_id: number
  pricing_id?: number | null
  channel_name: string
  channel_status: number
  channel_priority: number
  channel_weight: number
  effective_priority: number
  effective_weight: number
}

export type AliasRouteLayerDetail = Omit<AliasRouteLayer, 'members'> & {
  id: number
  alias: string
  members: AliasRouteMemberDetail[]
}

export type AliasRouteDetail = {
  alias: string
  visible_groups: string[]
  /** Alias plaza visibility: 1 enabled, 2 disabled. */
  status: number
  base_pricing?: AliasRouteSummary['base_pricing']
  layers: AliasRouteLayerDetail[]
}

export type AliasRouteMeta = {
  alias: string
  description: string
  icon: string
  tags: string
  vendor_id: number
  endpoints: string
  status: number
  name_rule: number
  sync_official: number
}

export type AliasRouteMetaInput = Omit<AliasRouteMeta, 'alias'>

export type AliasRouteCreatePayload = {
  alias: string
  visible_groups: string[]
  status?: number
}

export type AliasRouteSyncResult = {
  aliases: number
  members: number
}

export async function listAliasRoutes(): Promise<AliasRouteSummary[]> {
  const res = await api.get('/api/channel/alias_routes/')
  const items: AliasRouteSummary[] = res.data.data ?? []
  return items.map((summary) => ({
    ...summary,
    visible_groups: summary.visible_groups ?? [],
    channels: summary.channels ?? [],
    route_models: summary.route_models ?? [],
  }))
}

export async function getAliasRoute(alias: string): Promise<AliasRouteDetail> {
  const res = await api.get(`/api/channel/alias_routes/${encodeURIComponent(alias)}`)
  const detail: AliasRouteDetail = res.data.data
  return {
    ...detail,
    layers: (detail.layers ?? []).map((layer) => ({
      ...layer,
      members: layer.members ?? [],
    })),
  }
}

export async function saveAliasRoute(config: AliasRouteConfig): Promise<void> {
  await api.put(`/api/channel/alias_routes/${encodeURIComponent(config.alias)}`, config)
}

export async function deleteAliasRoute(alias: string): Promise<void> {
  await api.delete(`/api/channel/alias_routes/${encodeURIComponent(alias)}`)
}

export async function createAliasRoute(
  payload: AliasRouteCreatePayload,
): Promise<AliasRouteDetail> {
  const res = await api.post('/api/channel/alias_routes/', payload)
  const detail: AliasRouteDetail = res.data.data
  return {
    ...detail,
    visible_groups: detail.visible_groups ?? [],
    layers: (detail.layers ?? []).map((layer) => ({
      ...layer,
      members: layer.members ?? [],
    })),
  }
}

export async function getAliasRouteMeta(alias: string): Promise<AliasRouteMeta> {
  const res = await api.get(
    `/api/channel/alias_routes/${encodeURIComponent(alias)}/meta`,
  )
  return res.data.data
}

export async function saveAliasRouteMeta(
  alias: string,
  meta: AliasRouteMetaInput,
): Promise<void> {
  await api.put(
    `/api/channel/alias_routes/${encodeURIComponent(alias)}/meta`,
    meta,
  )
}

export async function syncAliasRoutes(): Promise<AliasRouteSyncResult> {
  const res = await api.post('/api/channel/alias_routes/sync')
  const result: AliasRouteSyncResult = res.data.data
  return result ?? { aliases: 0, members: 0 }
}