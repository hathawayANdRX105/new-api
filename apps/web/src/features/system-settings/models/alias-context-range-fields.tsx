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

type ContextRangeFieldsProps = {
  min: number | null
  max: number | null
  ariaMin: string
  ariaMax: string
  onCommit: (min: number | null, max: number | null) => void
}

/**
 * Lower/upper context bound pair for a range layer. Both bounds are optional:
 * an empty field commits `null` (unbounded). Commit happens on blur / Enter so
 * typing a multi-digit number does not commit intermediate values.
 */
export function ContextRangeFields({
  min,
  max,
  ariaMin,
  ariaMax,
  onCommit,
}: ContextRangeFieldsProps) {
  const [minDraft, setMinDraft] = useState(min == null ? '' : String(min))
  const [maxDraft, setMaxDraft] = useState(max == null ? '' : String(max))

  useEffect(() => {
    setMinDraft(min == null ? '' : String(min))
  }, [min])
  useEffect(() => {
    setMaxDraft(max == null ? '' : String(max))
  }, [max])

  const commit = () => {
    const nextMin = minDraft.trim() === '' ? null : Number(minDraft)
    const nextMax = maxDraft.trim() === '' ? null : Number(maxDraft)
    setMinDraft(nextMin == null ? '' : String(nextMin))
    setMaxDraft(nextMax == null ? '' : String(nextMax))
    if (nextMin !== min || nextMax !== max) onCommit(nextMin, nextMax)
  }

  const commitOnEnter = (event: React.KeyboardEvent<HTMLInputElement>) => {
    if (event.key === 'Enter') event.currentTarget.blur()
  }

  return (
    <>
      <Input
        type='number'
        min={0}
        value={minDraft}
        placeholder='0'
        aria-label={ariaMin}
        title={ariaMin}
        onChange={(event) => setMinDraft(event.target.value)}
        onBlur={commit}
        onKeyDown={commitOnEnter}
        className='h-7 w-20'
      />
      <span className='text-muted-foreground text-xs'>–</span>
      <Input
        type='number'
        min={0}
        value={maxDraft}
        placeholder='∞'
        aria-label={ariaMax}
        title={ariaMax}
        onChange={(event) => setMaxDraft(event.target.value)}
        onBlur={commit}
        onKeyDown={commitOnEnter}
        className='h-7 w-20'
      />
    </>
  )
}