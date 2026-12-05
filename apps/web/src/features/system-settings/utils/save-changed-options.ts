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
import { useCallback } from 'react'
import { useQueryClient } from '@tanstack/react-query'
import i18next from 'i18next'
import { toast } from 'sonner'

import { updateSystemOption } from '../api'

/**
 * Persist the changed fields of a settings form.
 *
 * Two properties matter here:
 *
 * - The option keys are independent, so they go out in parallel instead of
 *   stacking one round trip per field.
 * - A rejected write must not be reported as a saved form. The backend
 *   answers a business rejection with HTTP 200 plus `success: false`, which
 *   never rejects the request. Treating that as success would reset the form
 *   to values the server never stored, so the admin would see a clean form
 *   and an unchanged setting.
 *
 * `transform` lets a section normalize a value before it is written, for
 * keys that need a different shape than the form holds.
 *
 * The returned callback resolves to `true` when every field was stored and
 * `false` when at least one was rejected.
 */
export function useSaveChangedOptions() {
  const queryClient = useQueryClient()

  return useCallback(
    async (
      changedFields: Record<string, unknown>,
      transform?: (key: string, value: unknown) => string | number | boolean
    ): Promise<boolean> => {
      const entries = Object.entries(changedFields)
      if (entries.length === 0) {
        return true
      }

      const results = await Promise.all(
        entries.map(([key, value]) =>
          updateSystemOption({
            key,
            value: transform
              ? transform(key, value)
              : (value as string | number | boolean),
          })
        )
      )

      const rejected = results.find((result) => !result.success)
      if (rejected) {
        toast.error(rejected.message || i18next.t('Failed to update setting'))
        return false
      }

      // The admin console reads every setting from this query, so a saved
      // batch must refresh it or the form would keep showing stale values.
      await queryClient.invalidateQueries({ queryKey: ['system-options'] })
      toast.success(i18next.t('Setting updated successfully'))
      return true
    },
    [queryClient]
  )
}
