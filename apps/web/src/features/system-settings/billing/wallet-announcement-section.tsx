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
import { zodResolver } from '@hookform/resolvers/zod'
import type { Resolver } from 'react-hook-form'
import { useTranslation } from 'react-i18next'
import * as z from 'zod'

import {
  Form,
  FormControl,
  FormDescription,
  FormField,
  FormItem,
  FormLabel,
  FormMessage,
} from '@/components/ui/form'
import { Input } from '@/components/ui/input'
import { Switch } from '@/components/ui/switch'
import { Textarea } from '@/components/ui/textarea'

import { FormDirtyIndicator } from '../components/form-dirty-indicator'
import { FormNavigationGuard } from '../components/form-navigation-guard'
import {
  SettingsForm,
  SettingsFormGrid,
  SettingsFormGridItem,
  SettingsSwitchContent,
  SettingsSwitchItem,
} from '../components/settings-form-layout'
import { SettingsPageFormActions } from '../components/settings-page-context'
import { SettingsSection } from '../components/settings-section'
import { useSettingsForm } from '../hooks/use-settings-form'
import { useSaveChangedOptions } from '../utils/save-changed-options'

// ---------------------------------------------------------------------------
// Validation schema
// ---------------------------------------------------------------------------
//
// The option keys mirror the backend namespace (`general_setting.*`), so the
// form values are nested the same way the API stores them. `useSettingsForm`
// flattens the dirty fields back into dotted option keys on submit.

const walletAnnouncementSchema = z.object({
  general_setting: z.object({
    wallet_announcement_enabled: z.boolean(),
    wallet_announcement_title: z.string(),
    wallet_announcement_content: z.string(),
  }),
})

type WalletAnnouncementFormValues = z.infer<
  typeof walletAnnouncementSchema
>

type WalletAnnouncementSectionProps = {
  defaultValues: WalletAnnouncementFormValues
}

// ---------------------------------------------------------------------------
// Section component
// ---------------------------------------------------------------------------

/**
 * Owns the wallet page announcement banner: a master switch, a heading and
 * the body text. The banner is hidden server-side when the switch is off or
 * the body is empty, so the admin only has to clear the field to hide it.
 */
export function WalletAnnouncementSection(props: WalletAnnouncementSectionProps) {
  const { t } = useTranslation()
  const saveChangedOptions = useSaveChangedOptions()

  // -------------------------------------------------------------------------
  // Form state
  // -------------------------------------------------------------------------
  //
  // The save path goes through the shared helper: it writes the changed keys
  // in parallel and reports a rejected write, which keeps this form dirty
  // instead of resetting it to values the server never stored.

  const { form, handleSubmit, isDirty, isSubmitting } =
    useSettingsForm<WalletAnnouncementFormValues>({
      resolver: zodResolver(walletAnnouncementSchema) as Resolver<
        WalletAnnouncementFormValues,
        unknown,
        WalletAnnouncementFormValues
      >,
      defaultValues: props.defaultValues,
      onSubmit: async (_data, changedFields) =>
        saveChangedOptions(changedFields),
    })
  // While a write is in flight the fields are locked: the reset that follows
  // a successful save would otherwise discard whatever the admin typed
  // during that window.
  const saving = isSubmitting

  // -------------------------------------------------------------------------
  // Render
  // -------------------------------------------------------------------------

  return (
    <SettingsSection title={t('Wallet Announcement')}>
      <FormNavigationGuard when={isDirty} />

      <Form {...form}>
        <SettingsForm onSubmit={handleSubmit}>
          <SettingsPageFormActions
            onSave={handleSubmit}
            isSaving={saving}
            isSaveDisabled={!isDirty}
          />
          <FormDirtyIndicator isDirty={isDirty} />
          <SettingsFormGrid>
            {/* Visibility switch */}
            <SettingsFormGridItem span='full'>
              <FormField
                control={form.control}
                name='general_setting.wallet_announcement_enabled'
                render={({ field }) => (
                  <SettingsSwitchItem>
                    <SettingsSwitchContent>
                      <FormLabel>{t('Show Wallet Announcement')}</FormLabel>
                      <FormDescription>
                        {t(
                          'Show an announcement banner above the top-up card on the wallet page.'
                        )}
                      </FormDescription>
                    </SettingsSwitchContent>
                    <FormControl>
                      <Switch
                        checked={field.value}
                        onCheckedChange={field.onChange}
                        disabled={saving}
                      />
                    </FormControl>
                  </SettingsSwitchItem>
                )}
              />
            </SettingsFormGridItem>

            {/* Heading shown next to the banner icon */}
            <SettingsFormGridItem span='full'>
              <FormField
                control={form.control}
                name='general_setting.wallet_announcement_title'
                render={({ field }) => (
                  <FormItem>
                    <FormLabel>{t('Wallet Announcement Title')}</FormLabel>
                    <FormControl>
                      <Input
                        placeholder={t('Announcement')}
                        disabled={saving}
                        {...field}
                      />
                    </FormControl>
                    <FormDescription>
                      {t(
                        'Heading shown next to the announcement icon. Leave empty to use the default title.'
                      )}
                    </FormDescription>
                    <FormMessage />
                  </FormItem>
                )}
              />
            </SettingsFormGridItem>

            {/* Banner body */}
            <SettingsFormGridItem span='full'>
              <FormField
                control={form.control}
                name='general_setting.wallet_announcement_content'
                render={({ field }) => (
                  <FormItem>
                    <FormLabel>{t('Wallet Announcement Content')}</FormLabel>
                    <FormControl>
                      <Textarea
                        rows={4}
                        placeholder={t(
                          'Enter the announcement text shown on the wallet page.'
                        )}
                        disabled={saving}
                        {...field}
                      />
                    </FormControl>
                    <FormDescription>
                      {t(
                        'Leave empty to hide the banner. The banner is hidden when the content is empty.'
                      )}
                    </FormDescription>
                    <FormMessage />
                  </FormItem>
                )}
              />
            </SettingsFormGridItem>
          </SettingsFormGrid>
        </SettingsForm>
      </Form>
    </SettingsSection>
  )
}
