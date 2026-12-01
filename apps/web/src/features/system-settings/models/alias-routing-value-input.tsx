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
import { useEffect, useState } from 'react'

import { Input } from '@/components/ui/input'

type RoutingValueInputProps = {
  value: number | null
  fallback: number
  ariaLabel: string
  max: number
  onCommit: (value: number | null) => void
}

/**
 * Numeric routing cell that keeps a local draft so partial input does not
 * commit, and commits on blur / Enter. Empty input means "inherit the channel
 * value" (`null`).
 */
export function RoutingValueInput({
  value,
  fallback,
  ariaLabel,
  max,
  onCommit,
}: RoutingValueInputProps) {
  const [draft, setDraft] = useState(value == null ? '' : String(value))

  useEffect(() => {
    setDraft(value == null ? '' : String(value))
  }, [value])

  const commit = () => {
    const trimmed = draft.trim()
    const next =
      trimmed === '' ? null : Math.min(max, Math.max(0, Number(trimmed) || 0))
    setDraft(next == null ? '' : String(next))
    onCommit(next)
  }

  return (
    <Input
      type='number'
      min={0}
      max={max}
      value={draft}
      placeholder={String(fallback)}
      aria-label={ariaLabel}
      title={ariaLabel}
      onChange={(event) => setDraft(event.target.value)}
      onBlur={commit}
      onKeyDown={(event) => {
        if (event.key === 'Enter') event.currentTarget.blur()
      }}
      className='h-7 w-16 [appearance:textfield] [&::-webkit-inner-spin-button]:appearance-none [&::-webkit-outer-spin-button]:appearance-none'
    />
  )
}