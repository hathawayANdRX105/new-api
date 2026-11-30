import { combineBillingExpr } from '@/features/pricing/lib/billing-expr'
import type { UpdateOptionRequest } from '../types'
import type { ModelRatioData } from './model-pricing-core'

const numberMap = (value: string | undefined): Record<string, number> => {
  if (!value) return {}
  try {
    const parsed = JSON.parse(value)
    return parsed && typeof parsed === 'object' ? parsed : {}
  } catch {
    return {}
  }
}

const stringMap = (value: string | undefined): Record<string, string> => {
  if (!value) return {}
  try {
    const parsed = JSON.parse(value)
    return parsed && typeof parsed === 'object' ? parsed : {}
  } catch {
    return {}
  }
}

const optionValue = (options: UpdateOptionRequest[], key: string) =>
  options.find((option) => option.key === key)?.value

export function readAliasPricingData(
  options: UpdateOptionRequest[],
  alias: string,
): ModelRatioData {
  const price = numberMap(String(optionValue(options, 'ModelPrice') || ''))
  const ratio = numberMap(String(optionValue(options, 'ModelRatio') || ''))
  const cache = numberMap(String(optionValue(options, 'CacheRatio') || ''))
  const createCache = numberMap(String(optionValue(options, 'CreateCacheRatio') || ''))
  const completion = numberMap(String(optionValue(options, 'CompletionRatio') || ''))
  const image = numberMap(String(optionValue(options, 'ImageRatio') || ''))
  const audio = numberMap(String(optionValue(options, 'AudioRatio') || ''))
  const audioCompletion = numberMap(String(optionValue(options, 'AudioCompletionRatio') || ''))
  const mode = stringMap(String(optionValue(options, 'billing_setting.billing_mode') || ''))
  const expr = stringMap(String(optionValue(options, 'billing_setting.billing_expr') || ''))
  const contextTier = stringMap(String(optionValue(options, 'billing_setting.billing_context_tier') || ''))
  const contextCallTier = stringMap(String(optionValue(options, 'billing_setting.billing_context_tier_per_call') || ''))
  return {
    name: alias,
    price: price[alias] == null ? '' : String(price[alias]),
    ratio: ratio[alias] == null ? '' : String(ratio[alias]),
    cacheRatio: cache[alias] == null ? '' : String(cache[alias]),
    createCacheRatio: createCache[alias] == null ? '' : String(createCache[alias]),
    completionRatio: completion[alias] == null ? '' : String(completion[alias]),
    imageRatio: image[alias] == null ? '' : String(image[alias]),
    audioRatio: audio[alias] == null ? '' : String(audio[alias]),
    audioCompletionRatio:
      audioCompletion[alias] == null ? '' : String(audioCompletion[alias]),
    billingMode: mode[alias] as ModelRatioData['billingMode'],
    billingExpr: expr[alias],
    billingContextTier: contextTier[alias],
    billingContextTierPerCall: contextCallTier[alias],
  }
}

export function buildAliasPricingUpdates(
  options: UpdateOptionRequest[],
  data: ModelRatioData,
): UpdateOptionRequest[] {
  const price = numberMap(String(optionValue(options, 'ModelPrice') || ''))
  const ratio = numberMap(String(optionValue(options, 'ModelRatio') || ''))
  const cache = numberMap(String(optionValue(options, 'CacheRatio') || ''))
  const createCache = numberMap(String(optionValue(options, 'CreateCacheRatio') || ''))
  const completion = numberMap(String(optionValue(options, 'CompletionRatio') || ''))
  const image = numberMap(String(optionValue(options, 'ImageRatio') || ''))
  const audio = numberMap(String(optionValue(options, 'AudioRatio') || ''))
  const audioCompletion = numberMap(String(optionValue(options, 'AudioCompletionRatio') || ''))
  const mode = stringMap(String(optionValue(options, 'billing_setting.billing_mode') || ''))
  const expr = stringMap(String(optionValue(options, 'billing_setting.billing_expr') || ''))
  const contextTier = stringMap(String(optionValue(options, 'billing_setting.billing_context_tier') || ''))
  const contextCallTier = stringMap(String(optionValue(options, 'billing_setting.billing_context_tier_per_call') || ''))
  const name = data.name
  const setNumber = (target: Record<string, number>, value: string | undefined) => {
    if (!value) return
    const parsed = Number(value)
    if (Number.isFinite(parsed)) target[name] = parsed
  }
  delete price[name]
  delete ratio[name]
  delete cache[name]
  delete createCache[name]
  delete completion[name]
  delete image[name]
  delete audio[name]
  delete audioCompletion[name]
  const combined = combineBillingExpr(data.billingExpr || '', data.requestRuleExpr || '')
  if (combined) expr[name] = combined
  else delete expr[name]
  if (data.billingContextTier) contextTier[name] = data.billingContextTier
  else delete contextTier[name]
  if (data.billingContextTierPerCall) contextCallTier[name] = data.billingContextTierPerCall
  else delete contextCallTier[name]
  mode[name] = data.billingMode || 'per-token'
  setNumber(price, data.price)
  setNumber(ratio, data.ratio)
  setNumber(cache, data.cacheRatio)
  setNumber(createCache, data.createCacheRatio)
  setNumber(completion, data.completionRatio)
  setNumber(image, data.imageRatio)
  setNumber(audio, data.audioRatio)
  setNumber(audioCompletion, data.audioCompletionRatio)
  return [
    { key: 'ModelPrice', value: JSON.stringify(price, null, 2) },
    { key: 'ModelRatio', value: JSON.stringify(ratio, null, 2) },
    { key: 'CacheRatio', value: JSON.stringify(cache, null, 2) },
    { key: 'CreateCacheRatio', value: JSON.stringify(createCache, null, 2) },
    { key: 'CompletionRatio', value: JSON.stringify(completion, null, 2) },
    { key: 'ImageRatio', value: JSON.stringify(image, null, 2) },
    { key: 'AudioRatio', value: JSON.stringify(audio, null, 2) },
    { key: 'AudioCompletionRatio', value: JSON.stringify(audioCompletion, null, 2) },
    { key: 'billing_setting.billing_mode', value: JSON.stringify(mode, null, 2) },
    { key: 'billing_setting.billing_expr', value: JSON.stringify(expr, null, 2) },
    { key: 'billing_setting.billing_context_tier', value: JSON.stringify(contextTier, null, 2) },
    {
      key: 'billing_setting.billing_context_tier_per_call',
      value: JSON.stringify(contextCallTier, null, 2),
    },
  ]
}
