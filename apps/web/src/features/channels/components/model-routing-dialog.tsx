import { useEffect, useState } from 'react'
import { useQueryClient } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'

import { Dialog } from '@/components/dialog'
import { Button } from '@/components/ui/button'

import {
  deleteModelRouting,
  getModelRouting,
  updateModelRouting,
  type ModelRoutingUpdate,
} from '../api-model-routing'
import { NumericSpinnerInput } from './numeric-spinner-input'
import { channelsQueryKeys } from '../lib'

/**
 * Per-model routing editor. Opened by clicking a model chip on a channel card;
 * there is no repeated "model routing overrides" link on every card.
 *
 * Save sends only the fields that changed from the loaded effective values:
 * the backend keeps an omitted field at its stored value, so a priority-only
 * save never touches the model's weight override.
 */
export function ModelRoutingDialog({
  channelId,
  model,
  open,
  onOpenChange,
}: {
  channelId: number
  model: string | null
  open: boolean
  onOpenChange: (open: boolean) => void
}) {
  const { t } = useTranslation()
  const queryClient = useQueryClient()
  const [priority, setPriority] = useState(0)
  const [weight, setWeight] = useState(0)
  const [original, setOriginal] = useState({ priority: 0, weight: 0 })
  const [busy, setBusy] = useState(false)

  useEffect(() => {
    if (!open || !model) return
    let cancelled = false
    getModelRouting(channelId)
      .then((data) => {
        if (cancelled) return
        const found = data.models.find((m) => m.model === model)
        const p = found?.priority ?? data.priority
        const w = found?.weight ?? data.weight
        setPriority(p)
        setWeight(w)
        setOriginal({ priority: p, weight: w })
      })
      .catch(() => {
        if (cancelled) return
        // Reset to zeros-and-original so the dirty diff has no false diffs
        // against a previous open's values; Save stays enabled but a user who
        // ignores the toast and saves anyway sends nothing (both fields equal).
        setPriority(0)
        setWeight(0)
        setOriginal({ priority: 0, weight: 0 })
        toast.error(t('Failed to load model routing'))
      })
    return () => {
      cancelled = true
    }
  }, [open, model, channelId, t])

  const save = async () => {
    if (!model) return
    const patch: ModelRoutingUpdate = { channel_id: channelId, model }
    if (priority !== original.priority) patch.priority = priority
    if (weight !== original.weight) patch.weight = weight
    if (patch.priority === undefined && patch.weight === undefined) {
      onOpenChange(false)
      return
    }
    setBusy(true)
    try {
      await updateModelRouting(patch)
      await queryClient.invalidateQueries({ queryKey: channelsQueryKeys.all })
      onOpenChange(false)
    } catch (error) {
      toast.error(
        error instanceof Error ? error.message : t('Failed to update model routing')
      )
    } finally {
      setBusy(false)
    }
  }

  const reset = async () => {
    if (!model) return
    setBusy(true)
    try {
      await deleteModelRouting(channelId, model)
      await queryClient.invalidateQueries({ queryKey: channelsQueryKeys.all })
      onOpenChange(false)
    } catch (error) {
      toast.error(
        error instanceof Error ? error.message : t('Failed to reset model routing')
      )
    } finally {
      setBusy(false)
    }
  }

  return (
    <Dialog
      open={open}
      onOpenChange={onOpenChange}
      title={t('Model routing')}
      description={model ?? ''}
      contentHeight='auto'
      footer={
        <div className='flex w-full justify-end gap-2'>
          <Button variant='outline' onClick={() => void reset()} disabled={busy}>
            {t('Reset to channel default')}
          </Button>
          <Button onClick={() => void save()} disabled={busy}>
            {t('Save')}
          </Button>
        </div>
      }
    >
      <div className='grid grid-cols-2 gap-3 py-2'>
        <label className='flex items-center gap-2'>
          <span className='text-muted-foreground text-xs'>{t('Priority')}</span>
          <NumericSpinnerInput
            variant='bare'
            ariaLabel={`${t('Priority')}: ${model ?? ''}`}
            value={priority}
            onChange={setPriority}
            min={0}
            className='w-full'
          />
        </label>
        <label className='flex items-center gap-2'>
          <span className='text-muted-foreground text-xs'>{t('Weight')}</span>
          <NumericSpinnerInput
            variant='bare'
            ariaLabel={`${t('Weight')}: ${model ?? ''}`}
            value={weight}
            onChange={setWeight}
            min={0}
            className='w-full'
          />
        </label>
      </div>
    </Dialog>
  )
}
