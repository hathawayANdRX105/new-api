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
import { ArrowDown, ArrowUp } from 'lucide-react'
import { useTranslation } from 'react-i18next'

import { Button } from '@/components/ui/button'

type PageScrollButtonsProps = {
  onTop: () => void
  onBottom: () => void
  className?: string
}

/**
 * Fixed up/down scroll shortcuts for pages whose content scrolls inside a
 * panel rather than the window. Shared so every long list page exposes the
 * same affordance instead of copying the markup.
 */
export function PageScrollButtons({
  onTop,
  onBottom,
  className,
}: PageScrollButtonsProps) {
  const { t } = useTranslation()

  return (
    <div
      className={`fixed right-4 bottom-6 z-40 flex flex-col gap-1 ${className ?? ''}`}
    >
      <Button
        type='button'
        variant='outline'
        size='icon-sm'
        className='bg-[var(--float-surface)] shadow-md'
        aria-label={t('Back to top')}
        onClick={onTop}
      >
        <ArrowUp className='size-4' />
      </Button>
      <Button
        type='button'
        variant='outline'
        size='icon-sm'
        className='bg-[var(--float-surface)] shadow-md'
        aria-label={t('Back to bottom')}
        onClick={onBottom}
      >
        <ArrowDown className='size-4' />
      </Button>
    </div>
  )
}