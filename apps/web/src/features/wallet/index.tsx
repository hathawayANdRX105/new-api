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
import { useCallback, useEffect, useState } from 'react'
import { useTranslation } from 'react-i18next'

import { SectionPageLayout } from '@/components/layout'
import { useStatus } from '@/hooks/use-status'
import { useSystemConfig } from '@/hooks/use-system-config'
import { getSelf } from '@/lib/api'

import { BillingHistoryDialog } from './components/dialogs/billing-history-dialog'
import { CreemConfirmDialog } from './components/dialogs/creem-confirm-dialog'
import { PaymentConfirmDialog } from './components/dialogs/payment-confirm-dialog'
import { SubscriptionPlansCard } from './components/subscription-plans-card'
import { WalletAddFundsColumn } from './components/wallet-add-funds-column'
import { WalletStatsCard } from './components/wallet-stats-card'
import {
  useSubscriptionOverview,
  useTopupInfo,
  useWalletPayment,
} from './hooks'
import type { UserWalletData } from './types'

interface WalletProps {
  initialShowHistory?: boolean
}

export function Wallet(props: WalletProps) {
  const { t } = useTranslation()
  const [user, setUser] = useState<UserWalletData | null>(null)
  const [userLoading, setUserLoading] = useState(true)

  // ---------------------------------------------------------------------------
  // Data layer
  // ---------------------------------------------------------------------------

  const { status } = useStatus()
  const { currency } = useSystemConfig()
  const { topupInfo, presetAmounts, loading: topupLoading } = useTopupInfo()
  // Subscription data is loaded here (not inside the card) so the layout can
  // be decided during render instead of via a child-reported state.
  const overview = useSubscriptionOverview()

  // USD display ignores the stored rate entirely; every other display
  // currency converts through it.
  const effectiveUsdExchangeRate =
    currency?.quotaDisplayType === 'USD' ? 1 : currency?.usdExchangeRate || 1

  const fetchUser = useCallback(async () => {
    try {
      setUserLoading(true)
      const response = await getSelf()
      if (response.success && response.data) {
        setUser(response.data as UserWalletData)
      }
    } catch (error) {
      // eslint-disable-next-line no-console
      console.error('Failed to fetch user data:', error)
    } finally {
      setUserLoading(false)
    }
  }, [])

  useEffect(() => {
    fetchUser()
  }, [fetchUser])

  // ---------------------------------------------------------------------------
  // Interaction layer
  // ---------------------------------------------------------------------------

  const payment = useWalletPayment({ topupInfo, onPaymentSuccess: fetchUser })
  const { setBillingDialogOpen } = payment

  useEffect(() => {
    if (props.initialShowHistory) {
      setBillingDialogOpen(true)
      window.history.replaceState({}, '', window.location.pathname)
    }
  }, [props.initialShowHistory, setBillingDialogOpen])

  // ---------------------------------------------------------------------------
  // Derived state
  // ---------------------------------------------------------------------------

  // The subscription panel only earns a column when there is something to
  // show; while loading the panel is assumed present to avoid a layout jump.
  const showSubscriptionPanel = overview.isAvailable

  // ---------------------------------------------------------------------------
  // Render
  // ---------------------------------------------------------------------------

  return (
    <>
      <SectionPageLayout>
        <SectionPageLayout.Title>{t('Wallet')}</SectionPageLayout.Title>
        <SectionPageLayout.Content>
          <div className='mx-auto flex w-full max-w-7xl flex-col gap-4 sm:gap-5'>
            <WalletStatsCard user={user} loading={userLoading} />

            <div
              className={
                showSubscriptionPanel
                  ? 'grid min-w-0 gap-4 sm:gap-6 xl:grid-cols-[minmax(0,1.05fr)_minmax(0,0.95fr)] xl:items-start'
                  : 'grid gap-4'
              }
            >
              <WalletAddFundsColumn
                topupInfo={topupInfo}
                presetAmounts={presetAmounts}
                selectedPreset={payment.selectedPreset}
                onSelectPreset={payment.handleSelectPreset}
                topupAmount={payment.topupAmount}
                onTopupAmountChange={payment.handleTopupAmountChange}
                paymentAmount={payment.paymentAmount}
                calculating={payment.calculating}
                onPaymentMethodSelect={payment.handlePaymentMethodSelect}
                paymentLoading={payment.paymentLoading}
                redemptionCode={payment.redemption.redemptionCode}
                onRedemptionCodeChange={payment.redemption.setRedemptionCode}
                onRedeem={payment.redemption.submitCode}
                redeeming={payment.redemption.redeeming}
                topupLink={topupInfo?.topup_link}
                loading={topupLoading}
                priceRatio={(status?.price as number) || 1}
                usdExchangeRate={effectiveUsdExchangeRate}
                onOpenBilling={() => payment.setBillingDialogOpen(true)}
                creemProducts={topupInfo?.creem_products}
                enableCreemTopup={topupInfo?.enable_creem_topup}
                onCreemProductSelect={payment.creem.selectProduct}
                enableWaffoTopup={topupInfo?.enable_waffo_topup}
                waffoPayMethods={topupInfo?.waffo_pay_methods}
                waffoMinTopup={topupInfo?.waffo_min_topup}
                onWaffoMethodSelect={payment.handleWaffoMethodSelect}
                enableWaffoPancakeTopup={
                  topupInfo?.enable_waffo_pancake_topup
                }
                enableVmqTopup={topupInfo?.enable_vmq_topup}
                enableCodePayTopup={topupInfo?.enable_codepay_topup}
              />

              <SubscriptionPlansCard
                overview={overview}
                topupInfo={topupInfo}
                userQuota={user?.quota_display ?? 0}
                onPurchaseSuccess={fetchUser}
              />
            </div>
          </div>
        </SectionPageLayout.Content>
      </SectionPageLayout>

      <PaymentConfirmDialog
        open={payment.confirmDialogOpen}
        onOpenChange={payment.setConfirmDialogOpen}
        onConfirm={payment.handlePaymentConfirm}
        topupAmount={payment.topupAmount}
        paymentAmount={payment.paymentAmount}
        paymentMethod={payment.selectedPaymentMethod}
        calculating={payment.calculating}
        processing={payment.processing}
        discountRate={payment.discountRate}
        usdExchangeRate={effectiveUsdExchangeRate}
      />

      <BillingHistoryDialog
        open={payment.billingDialogOpen}
        onOpenChange={payment.setBillingDialogOpen}
      />

      <CreemConfirmDialog
        open={payment.creem.dialogOpen}
        onOpenChange={payment.creem.setDialogOpen}
        onConfirm={payment.creem.confirmPayment}
        product={payment.creem.selectedProduct}
        processing={payment.creem.processing}
      />
    </>
  )
}