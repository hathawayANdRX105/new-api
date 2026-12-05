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
import type { TFunction } from 'i18next'

import {
  getSubscriptionModeLabel,
  planExpireMode,
  planGrantMode,
  planMeasure,
} from '@/features/subscriptions/constants'
import {
  formatDuration,
  formatResetPeriod,
  getPlanUpgradeGroups,
} from '@/features/subscriptions/lib'
import type { SubscriptionPlan } from '@/features/subscriptions/types'
import { formatQuota } from '@/lib/format'

// ---------------------------------------------------------------------------
// Plan benefit copy
// ---------------------------------------------------------------------------
//
// Pure builder: the plan card only maps over the result, so the pricing and
// entitlement rules (which branch applies, which formatter wins) stay out of
// JSX and can be reasoned about without rendering React.

export function buildPlanBenefits(
  plan: SubscriptionPlan,
  t: TFunction
): string[] {
  const totalAmount = Number(
    plan.total_amount_display ?? plan.total_amount ?? 0
  )
  const limit = Number(plan.max_purchase_per_user || 0)
  const upgradeGroups = getPlanUpgradeGroups(plan)

  // A total-quota plan states the pool it grants; every other plan states
  // its per-group limits instead.
  let totalQuotaLabel: string | null = null
  if (planGrantMode(plan) === 'total') {
    totalQuotaLabel =
      totalAmount > 0
        ? `${t('Total Quota')}: ${formatQuota(totalAmount)}`
        : `${t('Total Quota')}: ${t('Unlimited')}`
  }

  const requestRuleLabels =
    planGrantMode(plan) !== 'total'
      ? (plan.request_rules || []).map((rule) =>
          planMeasure(plan) === 'quota'
            ? `${t('Group Limits')}: ${rule.group} · ${formatQuota(Number(rule.amount_display || 0))}`
            : `${t('Request Limits')}: ${rule.group} · ${rule.models.join(', ')} × ${rule.count}`
        )
      : []

  return [
    `${t('Expiry / Limit')}: ${getSubscriptionModeLabel(plan, t)}`,
    planExpireMode(plan) === 'time'
      ? `${t('Validity Period')}: ${formatDuration(plan, t)}`
      : null,
    planExpireMode(plan) === 'time' &&
    formatResetPeriod(plan, t) !== t('No Reset')
      ? `${t('Quota Reset')}: ${formatResetPeriod(plan, t)}`
      : null,
    totalQuotaLabel,
    ...requestRuleLabels,
    limit > 0 ? `${t('Purchase Limit')}: ${limit}` : null,
    upgradeGroups.length > 0
      ? `${t('Upgrade Groups')}: ${upgradeGroups.join(', ')}`
      : null,
  ].filter(Boolean) as string[]
}