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
import { useCallback, useEffect, useMemo, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'

import {
  getPublicPlans,
  getSelfSubscriptionFull,
  updateBillingPreference,
} from '@/features/subscriptions/api'
import type {
  PlanRecord,
  UserSubscriptionRecord,
} from '@/features/subscriptions/types'

// ---------------------------------------------------------------------------
// Subscription overview
// ---------------------------------------------------------------------------
//
// Owns the wallet page's subscription data so the page can decide its layout
// during render (single vs. two column) instead of waiting for a child to
// report availability back up through an effect.

export interface SubscriptionOverview {
  plans: PlanRecord[]
  activeSubscriptions: UserSubscriptionRecord[]
  allSubscriptions: UserSubscriptionRecord[]
  billingPreference: string
  loading: boolean
  refreshing: boolean
  /** Plans or subscriptions exist, so the panel is worth rendering. */
  isAvailable: boolean
  /** Purchases per plan id, for the per-plan purchase limit. */
  planPurchaseCountMap: Map<number, number>
  /** Plan id to title, for labelling subscription rows. */
  planTitleMap: Map<number, string>
  /** Refetch subscriptions silently (no spinner). */
  refreshSubscriptions: () => Promise<void>
  /** Refetch subscriptions with the refresh spinner. */
  refresh: () => Promise<void>
  changePreference: (preference: string) => Promise<void>
}

export function useSubscriptionOverview(): SubscriptionOverview {
  const { t } = useTranslation()

  // ---------------------------------------------------------------------------
  // Data layer
  // ---------------------------------------------------------------------------

  const [plans, setPlans] = useState<PlanRecord[]>([])
  const [activeSubscriptions, setActiveSubscriptions] = useState<
    UserSubscriptionRecord[]
  >([])
  const [allSubscriptions, setAllSubscriptions] = useState<
    UserSubscriptionRecord[]
  >([])
  const [billingPreference, setBillingPreference] =
    useState('subscription_first')
  const [loading, setLoading] = useState(true)
  const [refreshing, setRefreshing] = useState(false)

  const fetchPlans = useCallback(async () => {
    try {
      const res = await getPublicPlans()
      if (res.success) {
        setPlans(res.data || [])
      }
    } catch {
      setPlans([])
    }
  }, [])

  const fetchSelfSubscription = useCallback(async () => {
    try {
      const res = await getSelfSubscriptionFull()
      if (res.success && res.data) {
        setBillingPreference(
          res.data.billing_preference || 'subscription_first'
        )
        setActiveSubscriptions(res.data.subscriptions || [])
        setAllSubscriptions(res.data.all_subscriptions || [])
      }
    } catch {
      // ignore
    }
  }, [])

  // Plans and subscriptions are independent requests, so the initial load
  // must stay parallel: awaiting them one after the other would double the
  // time until the panel can render.
  useEffect(() => {
    const init = async () => {
      setLoading(true)
      await Promise.all([fetchPlans(), fetchSelfSubscription()])
      setLoading(false)
    }
    init()
  }, [fetchPlans, fetchSelfSubscription])

  // ---------------------------------------------------------------------------
  // Derived state
  // ---------------------------------------------------------------------------

  const isAvailable =
    loading || plans.length > 0 || allSubscriptions.length > 0

  const planPurchaseCountMap = useMemo(() => {
    const map = new Map<number, number>()
    for (const sub of allSubscriptions) {
      const planId = sub?.subscription?.plan_id
      if (!planId) continue
      map.set(planId, (map.get(planId) || 0) + 1)
    }
    return map
  }, [allSubscriptions])

  const planTitleMap = useMemo(() => {
    const map = new Map<number, string>()
    for (const p of plans) {
      if (p?.plan?.id) {
        map.set(p.plan.id, p.plan.title || '')
      }
    }
    return map
  }, [plans])

  // ---------------------------------------------------------------------------
  // Interaction handlers
  // ---------------------------------------------------------------------------

  const refreshSubscriptions = useCallback(async () => {
    await fetchSelfSubscription()
  }, [fetchSelfSubscription])

  const refresh = useCallback(async () => {
    setRefreshing(true)
    try {
      await fetchSelfSubscription()
    } finally {
      setRefreshing(false)
    }
  }, [fetchSelfSubscription])

  // Optimistic update: the switch moves immediately and only rolls back when
  // the server rejects the new preference.
  const changePreference = useCallback(
    async (preference: string) => {
      const previous = billingPreference
      setBillingPreference(preference)
      try {
        const res = await updateBillingPreference(preference)
        if (res.success) {
          toast.success(t('Updated successfully'))
          const normalized = res.data?.billing_preference || preference
          setBillingPreference(normalized)
        } else {
          toast.error(res.message || t('Update failed'))
          setBillingPreference(previous)
        }
      } catch {
        toast.error(t('Request failed'))
        setBillingPreference(previous)
      }
    },
    [billingPreference, t]
  )

  return {
    plans,
    activeSubscriptions,
    allSubscriptions,
    billingPreference,
    loading,
    refreshing,
    isAvailable,
    planPurchaseCountMap,
    planTitleMap,
    refreshSubscriptions,
    refresh,
    changePreference,
  }
}