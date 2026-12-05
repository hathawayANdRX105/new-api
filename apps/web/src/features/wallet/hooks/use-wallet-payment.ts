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
import { useCallback, useEffect, useRef, useState } from 'react'

import { DEFAULT_DISCOUNT_RATE, PAYMENT_TYPES } from '../constants'
import {
  dispatchSelectedPayment,
  getDefaultPaymentType,
  getMinTopupAmount,
  paymentMethodKey,
} from '../lib'
import type {
  PaymentMethod,
  PresetAmount,
  TopupInfo,
  WaffoPayMethod,
} from '../types'
import { useCreemPayment } from './use-creem-payment'
import { usePayment } from './use-payment'
import { useRedemption } from './use-redemption'
import { useWaffoPayment } from './use-waffo-payment'
import { useWaffoPancakePayment } from './use-waffo-pancake-payment'

// ---------------------------------------------------------------------------
// Wallet payment flow: amount, method and confirm dialog; Creem and
// redemption are delegated to their own hooks so the page only renders.
// ---------------------------------------------------------------------------

interface UseWalletPaymentOptions {
  topupInfo: TopupInfo | null
  /** Called after a payment succeeds so the page can refetch the wallet. */
  onPaymentSuccess: () => void | Promise<void>
}

export function useWalletPayment(options: UseWalletPaymentOptions) {
  // ---------------------------------------------------------------------------
  // Data layer
  // ---------------------------------------------------------------------------

  const [topupAmount, setTopupAmount] = useState(0)
  const [selectedPreset, setSelectedPreset] = useState<number | null>(null)
  const [selectedPaymentMethod, setSelectedPaymentMethod] =
    useState<PaymentMethod>()
  const [selectedWaffoMethodIndex, setSelectedWaffoMethodIndex] = useState<
    number | null
  >(null)
  const [paymentLoading, setPaymentLoading] = useState<string | null>(null)
  const [confirmDialogOpen, setConfirmDialogOpen] = useState(false)
  const [billingDialogOpen, setBillingDialogOpen] = useState(false)

  const {
    amount: paymentAmount,
    calculating,
    processing,
    calculatePaymentAmount,
    processPayment,
  } = usePayment()
  const { processing: waffoProcessing, processWaffoPayment } = useWaffoPayment()
  const { processing: pancakeProcessing, processWaffoPancakePayment } =
    useWaffoPancakePayment()
  const creem = useCreemPayment(options.onPaymentSuccess)
  const redemption = useRedemption(options.onPaymentSuccess)

  // ---------------------------------------------------------------------------
  // Derived state
  // ---------------------------------------------------------------------------

  const getCurrentPaymentType = useCallback(
    () =>
      selectedPaymentMethod?.type || getDefaultPaymentType(options.topupInfo),
    [selectedPaymentMethod, options.topupInfo]
  )

  const discountRate =
    options.topupInfo?.discount?.[topupAmount] || DEFAULT_DISCOUNT_RATE

  // Seed the amount once the config arrives; the ref keeps later refetches
  // from resetting a value the user already edited.
  const topupAmountInitializedRef = useRef(false)
  useEffect(() => {
    if (options.topupInfo && !topupAmountInitializedRef.current) {
      topupAmountInitializedRef.current = true
      const minTopup = getMinTopupAmount(options.topupInfo)
      setTopupAmount(minTopup)
      calculatePaymentAmount(minTopup, getDefaultPaymentType(options.topupInfo))
    }
  }, [options.topupInfo, calculatePaymentAmount])

  // ---------------------------------------------------------------------------
  // Interaction handlers
  // ---------------------------------------------------------------------------

  const handleSelectPreset = (preset: PresetAmount) => {
    setTopupAmount(preset.value)
    setSelectedPreset(preset.value)
    calculatePaymentAmount(preset.value, getCurrentPaymentType())
  }

  const handleTopupAmountChange = (amount: number) => {
    setTopupAmount(amount)
    setSelectedPreset(null)
    calculatePaymentAmount(amount, getCurrentPaymentType())
  }

  const handlePaymentMethodSelect = async (method: PaymentMethod) => {
    setSelectedPaymentMethod(method)
    setSelectedWaffoMethodIndex(null)
    setPaymentLoading(paymentMethodKey(method))

    try {
      // Below the gateway minimum there is nothing to confirm.
      const minTopup = getMinTopupAmount(options.topupInfo)
      if (topupAmount < minTopup) {
        return
      }
      await calculatePaymentAmount(topupAmount, method.type)
      setConfirmDialogOpen(true)
    } finally {
      setPaymentLoading(null)
    }
  }

  const handleWaffoMethodSelect = async (
    method: WaffoPayMethod,
    index: number
  ) => {
    setSelectedPaymentMethod({
      name: method.name,
      type: PAYMENT_TYPES.WAFFO,
      icon: method.icon,
    })
    setSelectedWaffoMethodIndex(index)
    setPaymentLoading(`waffo-${index}`)

    try {
      await calculatePaymentAmount(topupAmount, PAYMENT_TYPES.WAFFO)
      setConfirmDialogOpen(true)
    } finally {
      setPaymentLoading(null)
    }
  }

  const handlePaymentConfirm = async () => {
    if (!selectedPaymentMethod) return

    const success = await dispatchSelectedPayment(
      selectedPaymentMethod,
      topupAmount,
      selectedWaffoMethodIndex,
      {
        regular: processPayment,
        waffo: processWaffoPayment,
        waffoPancake: processWaffoPancakePayment,
      }
    )

    if (success) {
      setConfirmDialogOpen(false)
      await options.onPaymentSuccess()
    }
  }

  return {
    topupAmount,
    selectedPreset,
    selectedPaymentMethod,
    paymentLoading,
    confirmDialogOpen,
    setConfirmDialogOpen,
    billingDialogOpen,
    setBillingDialogOpen,
    paymentAmount,
    calculating,
    processing: processing || waffoProcessing || pancakeProcessing,
    discountRate,
    creem,
    redemption,
    handleSelectPreset,
    handleTopupAmountChange,
    handlePaymentMethodSelect,
    handleWaffoMethodSelect,
    handlePaymentConfirm,
  }
}