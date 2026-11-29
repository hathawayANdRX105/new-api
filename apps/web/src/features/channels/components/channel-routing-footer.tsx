import { useState } from 'react'
import { useQueryClient } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'

import { updateChannel } from '../api'
import { channelsQueryKeys } from '../lib'
import { NumericSpinnerInput } from './numeric-spinner-input'

/**
 * Channel-level routing controls, shown in the card footer: priority and
 * weight are edited here (not in the edit drawer). Used / Remaining live in
 * the card's stats grid above.
 *
 * The values come in as props from the channel row: fetching them per card
 * would mean one model-routing request per card on the channels page.
 * Saving invalidates the channel list, so the props refresh through the
 * normal query flow.
 *
 * Model chips open per-model overrides: a NULL override means "inherit the
 * channel default", an explicit value overrides it for that model only.
 */
export function ChannelRoutingFooter({
  channelId,
  priority,
  weight,
}: {
  channelId: number
  priority: number
  weight: number
}) {
  const { t } = useTranslation()
  const queryClient = useQueryClient()
  const [busy, setBusy] = useState(false)
  // A failed PUT leaves the props untouched (the server rejected the change),
  // so the spinner's prop-sync effect never fires and the rejected value stays
  // on screen. Bumping the key remounts the spinner back to the prop value.
  const [failedSave, setFailedSave] = useState(0)

  const saveChannel = async (field: 'priority' | 'weight', value: number) => {
    setBusy(true)
    try {
      await updateChannel(channelId, { [field]: value })
      await queryClient.invalidateQueries({ queryKey: channelsQueryKeys.all })
    } catch (error) {
      setFailedSave((n) => n + 1)
      toast.error(
        error instanceof Error ? error.message : t('Failed to update routing')
      )
    } finally {
      setBusy(false)
    }
  }

  return (
    <div
      className='mt-auto border-t px-2 py-2'
      onClick={(event) => event.stopPropagation()}
      onKeyDown={(event) => event.stopPropagation()}
    >
      {/* Equal columns with a centered divider and padding on both sides. */}
      <div className='grid grid-cols-2 divide-x divide-border/60'>
        <div className='flex min-w-0 items-center justify-between gap-0.5 pr-2'>
          <span className='text-muted-foreground min-w-0 truncate text-[10px]'>{t('Priority')}</span>
          <NumericSpinnerInput
            key={`priority-${failedSave}`}
            ariaLabel={t('Priority')}
            value={priority}
            onChange={(v) => void saveChannel('priority', v)}
            min={0}
            disabled={busy}
            className='w-[98px] shrink-0'
          />
        </div>
        <div className='flex min-w-0 items-center justify-between gap-0.5 pl-2'>
          <span className='text-muted-foreground min-w-0 truncate text-[10px]'>{t('Weight')}</span>
          <NumericSpinnerInput
            key={`weight-${failedSave}`}
            ariaLabel={t('Weight')}
            value={weight}
            onChange={(v) => void saveChannel('weight', v)}
            min={0}
            disabled={busy}
            className='w-[98px] shrink-0'
          />
        </div>
      </div>

    </div>
  )
}
