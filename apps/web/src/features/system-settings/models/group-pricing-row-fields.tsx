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
import { Info, Trash2 } from 'lucide-react'
import { useTranslation } from 'react-i18next'

import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { Switch } from '@/components/ui/switch'

export type GroupPricingRowFields = {
  name: string
  ratio: string
  topupRatio: string
  selectable: boolean
  description: string
}

type GroupPricingRowEditorProps = {
  row: GroupPricingRowFields
  duplicate: boolean
  onChange: (
    field: Exclude<keyof GroupPricingRowFields, never>,
    value: string | boolean,
  ) => void
  onShowDetail: () => void
  onRemove: () => void
}

/**
 * One pricing-group row as a compact list card: name + actions on the first
 * line, ratio fields and the selectable toggle on the lines below. Shared by
 * the mobile list and (via the fields) the desktop table so a field added in
 * one place cannot be forgotten in the other.
 */
export function GroupPricingRowFieldsEditor({
  row,
  duplicate,
  onChange,
  onShowDetail,
  onRemove,
}: GroupPricingRowEditorProps) {
  const { t } = useTranslation()

  return (
    <div className='space-y-3'>
      <div className='flex items-center gap-2'>
        <Input
          value={row.name}
          onChange={(event) => onChange('name', event.target.value)}
          aria-invalid={duplicate}
          className='min-w-0 flex-1 font-medium'
        />
        <Button
          variant='ghost'
          size='icon-sm'
          onClick={onShowDetail}
          disabled={!row.name.trim()}
          aria-label={t('Details')}
        >
          <Info className='h-4 w-4' />
        </Button>
        <Button
          variant='ghost'
          size='icon-sm'
          onClick={onRemove}
          aria-label={t('Delete')}
        >
          <Trash2 className='h-4 w-4' />
        </Button>
      </div>

      <div className='grid grid-cols-2 gap-2'>
        <label className='space-y-1 text-xs'>
          <span className='text-muted-foreground'>{t('Ratio')}</span>
          <Input
            type='number'
            min={0}
            step={0.1}
            value={row.ratio}
            onChange={(event) => onChange('ratio', event.target.value)}
          />
        </label>
        <label className='space-y-1 text-xs'>
          <span className='text-muted-foreground'>{t('Top-up ratio')}</span>
          <Input
            type='number'
            min={0}
            step={0.1}
            value={row.topupRatio}
            placeholder={t('Not set')}
            onChange={(event) => onChange('topupRatio', event.target.value)}
          />
        </label>
      </div>

      <label className='flex items-center justify-between rounded-md bg-muted/40 px-2.5 py-1.5 text-xs'>
        <span className='text-muted-foreground'>{t('User selectable')}</span>
        <Switch
          size='sm'
          checked={row.selectable}
          onCheckedChange={(checked) => onChange('selectable', checked === true)}
          aria-label={t('User selectable')}
        />
      </label>

      {row.selectable && (
        <Input
          value={row.description}
          placeholder={t('Group description')}
          onChange={(event) => onChange('description', event.target.value)}
        />
      )}
    </div>
  )
}