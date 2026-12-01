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
import { useTranslation } from 'react-i18next'

import { IconPicker } from '@/components/icon-picker'
import { JsonEditor } from '@/components/json-editor'
import { TagInput } from '@/components/tag-input'
import { Input } from '@/components/ui/input'
import {
  Select,
  SelectContent,
  SelectGroup,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from '@/components/ui/select'
import { Switch } from '@/components/ui/switch'
import { Textarea } from '@/components/ui/textarea'
import {
  ENDPOINT_TEMPLATES,
  getNameRuleOptions,
} from '@/features/models/constants'
import type { Vendor } from '@/features/models/types'

import type { AliasMetaDraft } from './alias-route-meta'

type AliasBasicTabProps = {
  alias: string
  meta: AliasMetaDraft
  metaTags: string[]
  vendors: Vendor[]
  onChange: (patch: Partial<AliasMetaDraft>) => void
}

/**
 * Basic-information tab of the alias dialog: identity, status, metadata and
 * endpoint configuration. Purely presentational; the dialog shell owns
 * loading and saving.
 */
export function AliasBasicTab({
  alias,
  meta,
  metaTags,
  vendors,
  onChange,
}: AliasBasicTabProps) {
  const { t } = useTranslation()

  return (
    <section className='space-y-4'>
      <h3 className='text-sm font-semibold'>{t('Basic Information')}</h3>

      <label className='block space-y-1.5'>
        <span className='text-sm font-medium'>{t('Alias')}</span>
        <Input value={alias} disabled />
        <span className='text-muted-foreground block text-xs'>
          {t('The unique identifier for this model')}
        </span>
      </label>

      <div className='flex items-center justify-between rounded-lg border p-3'>
        <div>
          <div className='text-sm font-medium'>{t('Status')}</div>
          <div className='text-muted-foreground text-xs'>
            {meta.enabled ? t('Enabled') : t('Disabled')}
          </div>
        </div>
        <Switch
          checked={meta.enabled}
          onCheckedChange={(checked) => onChange({ enabled: checked })}
        />
      </div>

      <div className='flex items-center justify-between rounded-lg border p-3'>
        <div>
          <div className='text-sm font-medium'>{t('Official Sync')}</div>
          <div className='text-muted-foreground text-xs'>
            {t('Sync this model with official upstream')}
          </div>
        </div>
        <Switch
          checked={meta.syncOfficial}
          onCheckedChange={(checked) => onChange({ syncOfficial: checked })}
        />
      </div>

      <label className='block space-y-1.5'>
        <span className='text-sm font-medium'>{t('Description')}</span>
        <Textarea
          rows={3}
          placeholder={t('Describe this model...')}
          value={meta.description}
          onChange={(event) => onChange({ description: event.target.value })}
        />
      </label>

      <div className='space-y-1.5'>
        <span className='text-sm font-medium'>{t('Icon')}</span>
        <IconPicker
          value={meta.icon}
          onChange={(value) => onChange({ icon: value })}
        />
        <p className='text-muted-foreground text-xs'>
          {t('@lobehub/icons key')}
        </p>
      </div>

      <div className='space-y-1.5'>
        <span className='text-sm font-medium'>{t('Vendor')}</span>
        <Select
          value={meta.vendorId}
          items={[
            { value: '0', label: t('None') },
            ...vendors.map((vendor) => ({
              value: String(vendor.id),
              label: vendor.name,
            })),
          ]}
          onValueChange={(value) => onChange({ vendorId: String(value) })}
        >
          <SelectTrigger className='w-full'>
            <SelectValue placeholder={t('Select vendor')} />
          </SelectTrigger>
          <SelectContent alignItemWithTrigger={false}>
            <SelectGroup>
              <SelectItem value='0'>{t('None')}</SelectItem>
              {vendors.map((vendor) => (
                <SelectItem key={vendor.id} value={String(vendor.id)}>
                  {vendor.name}
                </SelectItem>
              ))}
            </SelectGroup>
          </SelectContent>
        </Select>
      </div>

      <div className='space-y-1.5'>
        <span className='text-sm font-medium'>{t('Tags')}</span>
        <TagInput
          value={metaTags}
          onChange={(tags) => onChange({ tags: tags.join(',') })}
          placeholder={t('Add tags...')}
        />
        <p className='text-muted-foreground text-xs'>
          {t('Press Enter or comma to add tags')}
        </p>
      </div>

      <div className='space-y-1.5'>
        <span className='text-sm font-medium'>{t('Name Rule')}</span>
        <Select
          value={meta.nameRule}
          items={getNameRuleOptions(t).map((option) => ({
            value: String(option.value),
            label: option.label,
          }))}
          onValueChange={(value) => onChange({ nameRule: String(value ?? '0') })}
        >
          <SelectTrigger className='w-full'>
            <SelectValue placeholder={t('Select name rule')} />
          </SelectTrigger>
          <SelectContent alignItemWithTrigger={false}>
            <SelectGroup>
              {getNameRuleOptions(t).map((option) => (
                <SelectItem key={option.value} value={String(option.value)}>
                  {option.label}
                </SelectItem>
              ))}
            </SelectGroup>
          </SelectContent>
        </Select>
        <p className='text-muted-foreground text-xs'>
          {t('How this model name should match requests')}
        </p>
      </div>

      <div className='space-y-2'>
        <div className='flex flex-col gap-2 sm:flex-row sm:items-center sm:justify-between'>
          <span className='text-sm font-medium'>{t('Endpoints')}</span>
          <Select
            items={Object.keys(ENDPOINT_TEMPLATES).map((key) => ({
              value: key,
              label: key,
            }))}
            onValueChange={(value) => {
              if (typeof value !== 'string') return
              const template = ENDPOINT_TEMPLATES[value]
              if (!template) return
              onChange({
                endpoints: JSON.stringify({ [value]: template }, null, 2),
              })
            }}
          >
            <SelectTrigger size='sm' className='w-full sm:w-[200px]'>
              <SelectValue placeholder={t('Load template...')} />
            </SelectTrigger>
            <SelectContent alignItemWithTrigger={false}>
              <SelectGroup>
                {Object.keys(ENDPOINT_TEMPLATES).map((key) => (
                  <SelectItem key={key} value={key}>
                    {key}
                  </SelectItem>
                ))}
              </SelectGroup>
            </SelectContent>
          </Select>
        </div>
        <JsonEditor
          value={meta.endpoints || ''}
          onChange={(value) => onChange({ endpoints: value })}
          keyPlaceholder='endpoint_type'
          valuePlaceholder='{"path": "/v1/...", "method": "POST"}'
          keyLabel={t('Endpoint Type')}
          valueLabel={t('Configuration')}
          valueType='any'
          emptyMessage={t(
            'No endpoints configured. Switch to JSON mode or add rows to define endpoints.',
          )}
        />
      </div>
    </section>
  )
}
