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
import type { AliasRouteMemberDetail } from './api-alias-routes'
import type { ModelPricingSnapshot } from './model-pricing-snapshots'

export type MemberDraft = {
  channelId: string
  model: string
}

/**
 * Per-member pricing snapshot: the member override when present, otherwise the
 * alias-level snapshot. Kept here because both the override list and the member
 * dialog render it.
 */
export function toMemberPricingSnapshot(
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
      pricing.create_cache_ratio == null
        ? ''
        : String(pricing.create_cache_ratio),
    completionRatio: pricing.completion_ratio
      ? String(pricing.completion_ratio)
      : '',
    imageRatio: pricing.image_ratio == null ? '' : String(pricing.image_ratio),
    audioRatio: pricing.audio_ratio == null ? '' : String(pricing.audio_ratio),
    audioCompletionRatio:
      pricing.audio_completion_ratio == null
        ? ''
        : String(pricing.audio_completion_ratio),
    billingMode: pricing.billing_mode,
    billingExpr: pricing.billing_expr,
    billingContextTier: pricing.billing_context_tier,
    billingContextTierPerCall: pricing.billing_context_tier_per_call,
    hasConflict: false,
  }
}
