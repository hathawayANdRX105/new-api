import { useEffect, useState } from 'react'
import { useQuery } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'

import { IconPicker } from '@/components/icon-picker'
import { MultiSelect } from '@/components/multi-select'
import { TagInput } from '@/components/tag-input'
import { Button } from '@/components/ui/button'
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from '@/components/ui/dialog'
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
import { getVendors } from '@/features/models/api'
import { vendorsQueryKeys } from '@/features/models/lib/query-keys'
import { getGroups } from '@/features/users/api'

import {
  AliasStatusDisabled,
  AliasStatusEnabled,
  createAliasRoute,
  saveAliasRouteMeta,
  type AliasRouteMetaInput,
} from './api-alias-routes'
import { EMPTY_ALIAS_META, toAliasMetaInput } from './alias-route-meta'

type AliasRouteCreateDialogProps = {
  open: boolean
  onOpenChange: (open: boolean) => void
  onCreated: () => void
}

type CreateForm = {
  alias: string
  visibleGroups: string[]
  description: string
  icon: string
  tags: string
  vendorId: string
  endpoints: string
  enabled: boolean
}

const EMPTY_FORM: CreateForm = {
  alias: '',
  visibleGroups: [],
  description: '',
  icon: '',
  tags: '',
  vendorId: '0',
  endpoints: '',
  enabled: true,
}

function toMetaInput(form: CreateForm): AliasRouteMetaInput | null {
  // The create dialog has no name-rule / official-sync controls; it shares the
  // edit dialog's mapper with the form defaults so a new metadata field cannot
  // be persisted by one path and dropped by the other.
  const meta = toAliasMetaInput({
    ...EMPTY_ALIAS_META,
    description: form.description,
    icon: form.icon,
    tags: form.tags,
    vendorId: form.vendorId,
    endpoints: form.endpoints,
    enabled: form.enabled,
  })
  const hasMetadata =
    meta.description !== '' ||
    meta.icon !== '' ||
    meta.tags !== '' ||
    meta.vendor_id !== 0 ||
    meta.endpoints !== '' ||
    meta.status !== 1
  return hasMetadata ? meta : null
}

export function AliasRouteCreateDialog({
  open,
  onOpenChange,
  onCreated,
}: AliasRouteCreateDialogProps) {
  const { t } = useTranslation()
  const [form, setForm] = useState<CreateForm>(EMPTY_FORM)
  const [saving, setSaving] = useState(false)

  const groupsQuery = useQuery({
    queryKey: ['alias-route-groups'],
    queryFn: getGroups,
    enabled: open,
  })
  const vendorsQuery = useQuery({
    queryKey: vendorsQueryKeys.list(),
    queryFn: () => getVendors({ page_size: 1000 }),
    enabled: open,
  })

  const groups = groupsQuery.data?.data ?? []
  const vendors = vendorsQuery.data?.data?.items ?? []

  useEffect(() => {
    if (!open) return
    setForm(EMPTY_FORM)
  }, [open])

  const patch = (next: Partial<CreateForm>) =>
    setForm((previous) => ({ ...previous, ...next }))

  const alias = form.alias.trim()
  const canSubmit = alias !== '' && !saving

  const save = async () => {
    if (!canSubmit) return
    setSaving(true)
    try {
      // Create is an additive upsert (visible_groups + status only, never
      // layers), so a retried save re-posts it. Skipping it would drop a status
      // changed after a failed metadata write.
      await createAliasRoute({
        alias,
        visible_groups: form.visibleGroups,
        status: form.enabled ? AliasStatusEnabled : AliasStatusDisabled,
      })
      const meta = toMetaInput(form)
      if (meta) await saveAliasRouteMeta(alias, meta)
      toast.success(t('Alias created'))
      onCreated()
      onOpenChange(false)
    } finally {
      setSaving(false)
    }
  }

  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogContent className='flex max-h-[92dvh] flex-col gap-4 overflow-hidden rounded-lg max-sm:max-h-dvh max-sm:rounded-none sm:max-w-2xl'>
        <DialogHeader>
          <DialogTitle>{t('New alias')}</DialogTitle>
          <DialogDescription>
            {t('Create an alias model; routes and pricing can be configured afterwards.')}
          </DialogDescription>
        </DialogHeader>

        <div className='min-h-0 flex-1 overflow-y-auto overscroll-contain pr-1'>
        <div className='space-y-4'>
          <div className='grid gap-3 sm:grid-cols-2'>
            <label className='flex flex-col gap-1 text-xs font-medium sm:col-span-2'>
              <span>{t('Alias name')}</span>
              <Input
                value={form.alias}
                onChange={(event) => patch({ alias: event.target.value })}
                placeholder={t('Alias')}
                autoComplete='off'
              />
            </label>
            <label className='flex flex-col gap-1 text-xs font-medium sm:col-span-2'>
              <span>{t('Visible groups')}</span>
              <MultiSelect
                options={groups.map((group) => ({ label: group, value: group }))}
                selected={form.visibleGroups}
                onChange={(visibleGroups) => patch({ visibleGroups })}
                placeholder={t('Select groups')}
                emptyText={t('No matching results')}
              />
            </label>
          </div>

          <div className='space-y-3 border-t pt-4'>
            <h3 className='text-sm font-semibold'>{t('Basic info')}</h3>
            <div className='grid gap-3 sm:grid-cols-2'>
              <label className='flex flex-col gap-1 text-xs font-medium sm:col-span-2'>
                <span>{t('Description')}</span>
                <Input
                  value={form.description}
                  onChange={(event) => patch({ description: event.target.value })}
                  autoComplete='off'
                />
              </label>
              <div className='flex flex-col gap-1 text-xs font-medium'>
                <span>{t('Icon')}</span>
                <IconPicker
                  value={form.icon}
                  onChange={(value) => patch({ icon: value })}
                />
              </div>
              <label className='flex flex-col gap-1 text-xs font-medium'>
                <span>{t('Tags')}</span>
                <TagInput
                  value={form.tags
                    .split(',')
                    .map((tag) => tag.trim())
                    .filter(Boolean)}
                  onChange={(tags) => patch({ tags: tags.join(',') })}
                  placeholder={t('Add tags...')}
                />
              </label>
              <label className='flex flex-col gap-1 text-xs font-medium'>
                <span>{t('Vendor')}</span>
                <Select
                  value={form.vendorId}
                  items={[
                    { value: '0', label: t('None') },
                    ...vendors.map((vendor) => ({
                      value: String(vendor.id),
                      label: vendor.name,
                    })),
                  ]}
                  onValueChange={(value) => patch({ vendorId: value ?? '0' })}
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
              </label>
              <label className='flex flex-col gap-1 text-xs font-medium'>
                <span>{t('Endpoints')}</span>
                <Input
                  value={form.endpoints}
                  onChange={(event) => patch({ endpoints: event.target.value })}
                  placeholder='{"chat": {"path": "/v1/chat/completions"}}'
                  autoComplete='off'
                />
              </label>
              <div className='flex items-center justify-between gap-3 rounded-lg border px-3 py-2 sm:col-span-2'>
                <span className='text-xs font-medium'>{t('Status')}</span>
                <Switch
                  checked={form.enabled}
                  onCheckedChange={(enabled) => patch({ enabled })}
                />
              </div>
            </div>
          </div>
        </div>
        </div>

        <DialogFooter>
          <Button type='button' variant='outline' onClick={() => onOpenChange(false)}>
            {t('Cancel')}
          </Button>
          <Button type='button' onClick={() => void save()} disabled={!canSubmit}>
            {t('Create')}
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  )
}