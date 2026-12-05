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
import type {
  CreemProduct,
  PaymentMethod,
  PresetAmount,
  TopupInfo,
  WaffoPayMethod,
} from '../types'
import { RechargeFormCard } from './recharge-form-card'
import { WalletAnnouncementBanner } from './wallet-announcement-banner'

interface WalletAddFundsColumnProps {
  topupInfo: TopupInfo | null
  presetAmounts: PresetAmount[]
  selectedPreset: number | null
  onSelectPreset: (preset: PresetAmount) => void
  topupAmount: number
  onTopupAmountChange: (amount: number) => void
  paymentAmount: number
  calculating: boolean
  onPaymentMethodSelect: (method: PaymentMethod) => void
  paymentLoading: string | null
  redemptionCode: string
  onRedemptionCodeChange: (code: string) => void
  onRedeem: () => void
  redeeming: boolean
  topupLink?: string
  loading?: boolean
  priceRatio?: number
  usdExchangeRate?: number
  onOpenBilling?: () => void
  creemProducts?: CreemProduct[]
  enableCreemTopup?: boolean
  onCreemProductSelect?: (product: CreemProduct) => void
  enableWaffoTopup?: boolean
  waffoPayMethods?: WaffoPayMethod[]
  waffoMinTopup?: number
  onWaffoMethodSelect?: (method: WaffoPayMethod, index: number) => void
  enableWaffoPancakeTopup?: boolean
  enableVmqTopup?: boolean
  enableCodePayTopup?: boolean
}

// ---------------------------------------------------------------------------
// Add-funds column
// ---------------------------------------------------------------------------
//
// Pure composition: the column owns no state, it only stacks the optional
// announcement above the recharge form so the page stays a layout shell.

export function WalletAddFundsColumn(props: WalletAddFundsColumnProps) {
  // ---------------------------------------------------------------------------
  // Derived state
  // ---------------------------------------------------------------------------

  const announcement = props.topupInfo?.wallet_announcement
  const showAnnouncement = !!announcement?.enabled

  // ---------------------------------------------------------------------------
  // Render
  // ---------------------------------------------------------------------------

  return (
    <div
      id='wallet-add-funds'
      className='flex min-w-0 flex-col gap-4 scroll-mt-4'
    >
      {showAnnouncement && announcement ? (
        <WalletAnnouncementBanner
          title={announcement.title}
          content={announcement.content}
        />
      ) : null}

      <RechargeFormCard
        topupInfo={props.topupInfo}
        presetAmounts={props.presetAmounts}
        selectedPreset={props.selectedPreset}
        onSelectPreset={props.onSelectPreset}
        topupAmount={props.topupAmount}
        onTopupAmountChange={props.onTopupAmountChange}
        paymentAmount={props.paymentAmount}
        calculating={props.calculating}
        onPaymentMethodSelect={props.onPaymentMethodSelect}
        paymentLoading={props.paymentLoading}
        redemptionCode={props.redemptionCode}
        onRedemptionCodeChange={props.onRedemptionCodeChange}
        onRedeem={props.onRedeem}
        redeeming={props.redeeming}
        topupLink={props.topupLink}
        loading={props.loading}
        priceRatio={props.priceRatio}
        usdExchangeRate={props.usdExchangeRate}
        onOpenBilling={props.onOpenBilling}
        creemProducts={props.creemProducts}
        enableCreemTopup={props.enableCreemTopup}
        onCreemProductSelect={props.onCreemProductSelect}
        enableWaffoTopup={props.enableWaffoTopup}
        waffoPayMethods={props.waffoPayMethods}
        waffoMinTopup={props.waffoMinTopup}
        onWaffoMethodSelect={props.onWaffoMethodSelect}
        enableWaffoPancakeTopup={props.enableWaffoPancakeTopup}
        enableVmqTopup={props.enableVmqTopup}
        enableCodePayTopup={props.enableCodePayTopup}
      />
    </div>
  )
}