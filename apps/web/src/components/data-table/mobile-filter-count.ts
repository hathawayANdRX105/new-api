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
import type { ColumnFiltersState } from '@tanstack/react-table'

/**
 * A column filter is active when it holds a value that actually narrows the
 * result set. Array filters use the `all` sentinel to mean "no selection", so
 * that entry must not count.
 */
function isActiveColumnFilter(filter: ColumnFiltersState[number]): boolean {
  const value = filter.value
  if (Array.isArray(value)) return value.some((entry) => entry !== 'all')
  return Boolean(value) && value !== 'all'
}

/**
 * Number of active filters for the mobile filter dock badge. The search box
 * feeds `globalFilter`; every other filter is a column filter. Deriving the
 * count here keeps each feature from re-implementing (and diverging on) the
 * same tally.
 */
export function getActiveFilterCount(
  globalFilter: string | undefined,
  columnFilters: ColumnFiltersState,
): number {
  return (
    (globalFilter?.trim() ? 1 : 0) +
    columnFilters.filter(isActiveColumnFilter).length
  )
}