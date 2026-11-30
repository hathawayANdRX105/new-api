import { useEffect, useRef, useState } from 'react'
import { useTranslation } from 'react-i18next'

import { Button } from '@/components/ui/button'
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from '@/components/ui/dialog'
import { Switch } from '@/components/ui/switch'
import { combineBillingExpr } from '@/features/pricing/lib/billing-expr'

import type {
  AliasRouteMemberDetail,
  AliasRoutePricing,
  AliasRouteSummary,
} from './api-alias-routes'
import {
  ModelPricingEditorPanel,
  type ModelPricingEditorPanelHandle,
} from './model-pricing-sheet'
import type { ModelRatioData } from './model-pricing-core'

type AliasRouteMemberDialogProps = {
  open: boolean
  onOpenChange: (open: boolean) => void
  member: AliasRouteMemberDetail | null
  basePricing?: AliasRouteSummary['base_pricing']
  onSave: (pricing: AliasRoutePricing | null) => void
}

function numberValue(value: number | null | undefined): string {
  return value == null ? '' : String(value)
}

function toPricingData(
  pricing: AliasRoutePricing | null | undefined,
  base?: AliasRouteSummary['base_pricing'],
  name = ''
): ModelRatioData {
  if (pricing) {
    return {
      name,
      price: numberValue(pricing.price),
      ratio: numberValue(pricing.ratio),
      completionRatio: numberValue(pricing.completion_ratio),
      cacheRatio: numberValue(pricing.cache_ratio),
      createCacheRatio: numberValue(pricing.create_cache_ratio),
      imageRatio: numberValue(pricing.image_ratio),
      audioRatio: numberValue(pricing.audio_ratio),
      audioCompletionRatio: numberValue(pricing.audio_completion_ratio),
      billingMode: pricing.billing_mode as ModelRatioData['billingMode'],
      billingExpr: pricing.billing_expr,
      billingContextTier: pricing.billing_context_tier,
      billingContextTierPerCall: pricing.billing_context_tier_per_call,
    }
  }
  if (base) {
    return {
      name,
      price: base.quota_type === 1 ? numberValue(base.model_price) : '',
      ratio: base.quota_type === 1 ? '' : numberValue(base.model_ratio),
      completionRatio: numberValue(base.completion_ratio),
      billingMode: (base.billing_mode || 'per-token') as ModelRatioData['billingMode'],
      billingExpr: base.billing_expr,
    }
  }
  return { name }
}

function toRoutePricing(data: ModelRatioData): AliasRoutePricing {
  return {
    billing_mode: data.billingMode || 'per-token',
    price: Number(data.price) || 0,
    ratio: Number(data.ratio) || 0,
    completion_ratio: Number(data.completionRatio) || 0,
    cache_ratio: data.cacheRatio ? Number(data.cacheRatio) : undefined,
    create_cache_ratio: data.createCacheRatio ? Number(data.createCacheRatio) : undefined,
    image_ratio: data.imageRatio ? Number(data.imageRatio) : undefined,
    audio_ratio: data.audioRatio ? Number(data.audioRatio) : undefined,
    audio_completion_ratio: data.audioCompletionRatio
      ? Number(data.audioCompletionRatio)
      : undefined,
    billing_expr: combineBillingExpr(data.billingExpr || '', data.requestRuleExpr || ''),
    billing_context_tier: data.billingContextTier,
    billing_context_tier_per_call: data.billingContextTierPerCall,
  }
}

export function AliasRouteMemberDialog({
  open,
  onOpenChange,
  member,
  basePricing,
  onSave,
}: AliasRouteMemberDialogProps) {
  const { t } = useTranslation()
  const pricingRef = useRef<ModelPricingEditorPanelHandle>(null)
  const [overridePricing, setOverridePricing] = useState(false)
  const [saving, setSaving] = useState(false)

  useEffect(() => {
    if (!open) return
    setOverridePricing(Boolean(member?.pricing))
  }, [open, member])

  const save = async () => {
    if (!member) return
    setSaving(true)
    try {
      let pricing: AliasRoutePricing | null = null
      if (overridePricing) {
        const data = await pricingRef.current?.commitDraft()
        if (!data) return
        pricing = toRoutePricing(data)
      }
      onSave(pricing)
      onOpenChange(false)
    } finally {
      setSaving(false)
    }
  }

  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogContent className='flex max-h-[92svh] flex-col overflow-hidden rounded-lg sm:max-w-4xl'>
        <DialogHeader>
          <DialogTitle>
            {t('Scheduling Model')} · {t('Pricing')}
          </DialogTitle>
          <DialogDescription>
            {member ? `${member.channel_name} → ${member.upstream_model}` : ''}
          </DialogDescription>
        </DialogHeader>

        <div className='min-h-0 flex-1 space-y-3 overflow-y-auto pr-1'>
          <div className='flex items-center justify-between gap-3 rounded-lg border p-3'>
            <div>
              <div className='text-sm font-medium'>{t('Pricing')}</div>
              <div className='text-muted-foreground text-xs'>
                {overridePricing ? t('Override') : t('Inherited')}
              </div>
            </div>
            <Switch checked={overridePricing} onCheckedChange={setOverridePricing} />
          </div>
          {overridePricing ? (
            <ModelPricingEditorPanel
              ref={pricingRef}
              editData={toPricingData(
                member?.pricing,
                basePricing,
                member?.upstream_model || ''
              )}
              className='rounded-lg border'
            />
          ) : (
            <div className='text-muted-foreground rounded-lg border border-dashed p-6 text-center text-sm'>
              {t('Inherited')}
            </div>
          )}
        </div>

        <DialogFooter className='shrink-0'>
          <Button type='button' variant='outline' onClick={() => onOpenChange(false)}>
            {t('Cancel')}
          </Button>
          <Button type='button' onClick={() => void save()} disabled={saving || !member}>
            {t('Save')}
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  )
}
