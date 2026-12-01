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
import { Plus } from 'lucide-react'
import { useTranslation } from 'react-i18next'

import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogHeader,
  DialogTitle,
} from '@/components/ui/dialog'
import type {
  AliasRouteLayerDetail,
  AliasRouteMemberDetail,
} from './api-alias-routes'

type AliasPricingOverridePickerProps = {
  open: boolean
  onOpenChange: (open: boolean) => void
  candidates: Array<{
    layer: AliasRouteLayerDetail
    member: AliasRouteMemberDetail
  }>
  layerLabel: (layer: AliasRouteLayerDetail) => string
  onPick: (layerId: number, member: AliasRouteMemberDetail) => void
}

/**
 * Picker for "add pricing override": lists mapped models that do not have an
 * override yet. Split out of the alias dialog so the dialog shell only owns
 * data loading and saving.
 */
export function AliasPricingOverridePicker({
  open,
  onOpenChange,
  candidates,
  layerLabel,
  onPick,
}: AliasPricingOverridePickerProps) {
  const { t } = useTranslation()

  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogContent className='max-h-[80dvh] sm:max-w-lg'>
        <DialogHeader>
          <DialogTitle>{t('Add pricing override')}</DialogTitle>
          <DialogDescription>
            {t('Choose a mapped model to override the alias pricing.')}
          </DialogDescription>
        </DialogHeader>
        {candidates.length === 0 ? (
          <p className='text-muted-foreground text-sm'>
            {t('All mapped models already have pricing overrides.')}
          </p>
        ) : (
          <div className='max-h-[60vh] space-y-1 overflow-y-auto pr-1'>
            {candidates.map(({ layer, member }) => (
              <button
                key={member.id}
                type='button'
                className='hover:bg-muted/60 flex w-full items-start justify-between gap-2 rounded-md border p-2 text-left'
                onClick={() => {
                  onPick(layer.id, member)
                  onOpenChange(false)
                }}
              >
                <span className='min-w-0'>
                  <span className='block truncate text-sm'>
                    {member.channel_name} → {member.upstream_model}
                  </span>
                  <span className='text-muted-foreground block text-xs'>
                    {layerLabel(layer)}
                  </span>
                </span>
                <Plus className='mt-0.5 size-4 shrink-0' />
              </button>
            ))}
          </div>
        )}
      </DialogContent>
    </Dialog>
  )
}