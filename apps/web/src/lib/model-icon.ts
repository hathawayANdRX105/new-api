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
import { CATEGORY_ICON_KEYS, getModelCategory } from './model-categories'

/**
 * Best-effort brand icon derived from a model name. Explicit metadata icons
 * must take precedence; this only fills the gap for aliases created without
 * one. The mapping lives on the category rules so a new vendor category
 * cannot exist without an icon decision.
 */
export function resolveModelIconKey(modelName?: string): string | undefined {
  if (!modelName) return undefined
  return CATEGORY_ICON_KEYS[getModelCategory(modelName)]
}