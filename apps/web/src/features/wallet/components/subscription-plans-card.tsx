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
import { Crown } from 'lucide-react'
import { useMemo, useState } from 'react'
import { useTranslation } from 'react-i18next'

import { Separator } from '@/components/ui/separator'
import { TitledCard } from '@/components/ui/titled-card'
import { SubscriptionPurchaseDialog } from '@/features/subscriptions/components/dialogs/subscription-purchase-dialog'
import type { PlanRecord } from '@/features/subscriptions/types'
import { buildPlanBenefits } from '@/features/wallet/lib'

import type { SubscriptionOverview } from '../hooks'
import type { TopupInfo } from '../types'
import { BillingPreferenceSection } from './billing-preference-section'
import { PlanCard } from './plan-card'
import { SubscriptionRow } from './subscription-row'
import { SubscriptionPlansSkeleton } from './subscription-plans-skeleton'

interface SubscriptionPlansCardProps {
  /** Plans, subscriptions, preference and maps, owned by the page hook. */
  overview: SubscriptionOverview
  topupInfo: TopupInfo | null
  userQuota?: number
  onPurchaseSuccess?: () => void | Promise<void>
}

export function SubscriptionPlansCard(props: SubscriptionPlansCardProps) {
  const { t } = useTranslation()
  const overview = props.overview

  const [purchaseOpen, setPurchaseOpen] = useState(false)
  const [selectedPlan, setSelectedPlan] = useState<PlanRecord | null>(null)

  // ---------------------------------------------------------------------------
  // Derived state
  // ---------------------------------------------------------------------------
  // No fetching happens here: the page-level hook already loaded everything,
  // so this layer only adds the one value the hook cannot own — a clock read
  // shared by every row rendered in this pass.

  // Rows receive this timestamp instead of calling `Date.now()` themselves, so
  // "expired" and "days remaining" cannot disagree between two rows.
  const now = Date.now() / 1000
  const hasAny = overview.allSubscriptions.length > 0

  // Epay-style gateways are dispatched inside the purchase dialog; stripe,
  // creem and waffo have their own flows and must not be listed here.
  const paymentMethods = useMemo(
    () =>
      (props.topupInfo?.pay_methods || []).filter(
        (m) =>
          m?.type &&
          m.type !== 'stripe' &&
          m.type !== 'creem' &&
          m.type !== 'waffo' &&
          m.type !== 'waffo_pancake'
      ),
    [props.topupInfo?.pay_methods]
  )

  // ---------------------------------------------------------------------------
  // Render
  // ---------------------------------------------------------------------------

  if (overview.loading) {
    return <SubscriptionPlansSkeleton />
  }

  if (overview.plans.length === 0 && !hasAny) {
    return null
  }

  return (
    <>
      <TitledCard
        title={t('Subscription Plans')}
        description={t('Subscribe to a plan for model access')}
        icon={<Crown className='h-4 w-4' />}
        iconTone='warning'
        disableHoverEffect
        className='bg-card-surface backdrop-blur-card'
        contentClassName='space-y-4 sm:space-y-5'
      >
        {/* My subscriptions & billing preference */}
        <div className='bg-muted/30 border-border rounded-lg border p-3 sm:p-4'>
          <BillingPreferenceSection
            billingPreference={overview.billingPreference}
            activeCount={overview.activeSubscriptions.length}
            totalCount={overview.allSubscriptions.length}
            refreshing={overview.refreshing}
            onPreferenceChange={overview.changePreference}
            onRefresh={overview.refresh}
          />

          {hasAny && (
            <>
              <Separator className='my-3' />
              <div className='max-h-64 space-y-3 overflow-y-auto pr-1'>
                {overview.allSubscriptions.map((sub) => (
                  <SubscriptionRow
                    key={sub.subscription?.id}
                    record={sub}
                    planTitle={
                      overview.planTitleMap.get(sub.subscription?.plan_id) || ''
                    }
                    now={now}
                  />
                ))}
              </div>
            </>
          )}

          {!hasAny && (
            <p className='text-muted-foreground mt-2 text-xs'>
              {t('Subscribe to a plan for model access')}
            </p>
          )}
        </div>

        {/* Available plans grid */}
        {overview.plans.length > 0 ? (
          <div className='grid grid-cols-1 gap-3 2xl:grid-cols-2 2xl:gap-4'>
            {overview.plans.map((p, index) => {
              const plan = p?.plan
              if (!plan) return null
              const purchaseCount =
                overview.planPurchaseCountMap.get(plan.id) || 0
              return (
                <PlanCard
                  key={plan.id}
                  plan={plan}
                  isPopular={index === 0 && overview.plans.length > 1}
                  purchaseCount={purchaseCount}
                  benefits={buildPlanBenefits(plan, t)}
                  onSubscribe={() => {
                    setSelectedPlan(p)
                    setPurchaseOpen(true)
                  }}
                />
              )
            })}
          </div>
        ) : (
          <p className='text-muted-foreground py-4 text-center text-sm'>
            {t('No plans available')}
          </p>
        )}
      </TitledCard>

      {/* Purchase dialog wiring: the dialog owns the payment flow, the card
          only feeds it the selected plan and refreshes the list on close. */}
      <SubscriptionPurchaseDialog
        open={purchaseOpen}
        onOpenChange={(open) => {
          setPurchaseOpen(open)
          if (!open) {
            void overview.refreshSubscriptions()
          }
        }}
        plan={selectedPlan}
        enableStripe={!!props.topupInfo?.enable_stripe_topup}
        enableCreem={!!props.topupInfo?.enable_creem_topup}
        enableWaffoPancake={!!props.topupInfo?.enable_waffo_pancake_topup}
        enableOnlineTopUp={!!props.topupInfo?.enable_online_topup}
        enableVmqTopUp={!!props.topupInfo?.enable_vmq_topup}
        enableCodePayTopUp={!!props.topupInfo?.enable_codepay_topup}
        methods={paymentMethods}
        userQuota={props.userQuota}
        onPurchaseSuccess={props.onPurchaseSuccess}
        purchaseLimit={
          selectedPlan?.plan?.max_purchase_per_user
            ? Number(selectedPlan.plan.max_purchase_per_user)
            : undefined
        }
        purchaseCount={
          selectedPlan?.plan?.id
            ? overview.planPurchaseCountMap.get(selectedPlan.plan.id)
            : undefined
        }
      />
    </>
  )
}