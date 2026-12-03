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
import type { AliasRouteMeta, AliasRouteMetaInput } from './api-alias-routes'

/**
 * Editable metadata for an alias, kept as strings so numeric inputs can be
 * empty mid-edit without fighting the form state.
 */
export type AliasMetaDraft = {
  description: string
  icon: string
  tags: string
  vendorId: string
  endpoints: string
  nameRule: string
  syncOfficial: boolean
  enabled: boolean
}

export const EMPTY_ALIAS_META: AliasMetaDraft = {
  description: '',
  icon: '',
  tags: '',
  vendorId: '0',
  endpoints: '',
  nameRule: '0',
  syncOfficial: true,
  enabled: true,
}

export function toAliasMetaDraft(
  meta: AliasRouteMeta | null,
  aliasStatus?: number,
): AliasMetaDraft {
  if (!meta) {
    return aliasStatus === undefined
      ? EMPTY_ALIAS_META
      : { ...EMPTY_ALIAS_META, enabled: aliasStatus !== 2 }
  }
  return {
    description: meta.description ?? '',
    icon: meta.icon ?? '',
    tags: meta.tags ?? '',
    vendorId: String(meta.vendor_id ?? 0),
    endpoints: meta.endpoints ?? '',
    nameRule: String(meta.name_rule ?? 0),
    syncOfficial: (meta.sync_official ?? 1) === 1,
    // The alias profile's status is the plaza visibility switch; the models
    // row status is legacy and no longer decides whether the alias is listed.
    enabled: aliasStatus === undefined ? meta.status === 1 : aliasStatus !== 2,
  }
}

/**
 * Single mapper from draft to API payload. Both the create and edit dialogs
 * use it so a new metadata field cannot be persisted by one path and dropped
 * by the other.
 */
export function toAliasMetaInput(meta: AliasMetaDraft): AliasRouteMetaInput {
  return {
    description: meta.description.trim(),
    icon: meta.icon.trim(),
    tags: meta.tags.trim(),
    vendor_id: Number(meta.vendorId) || 0,
    endpoints: meta.endpoints.trim(),
    name_rule: Number(meta.nameRule) || 0,
    sync_official: meta.syncOfficial ? 1 : 0,
    status: meta.enabled ? 1 : 0,
  }
}