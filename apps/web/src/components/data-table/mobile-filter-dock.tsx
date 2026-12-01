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
import { Filter, X } from 'lucide-react'
import { useEffect, useState, type CSSProperties, type ReactNode } from 'react'
import { createPortal } from 'react-dom'
import { useTranslation } from 'react-i18next'

import { Button } from '@/components/ui/button'

type MobileFilterDockProps = {
  toolbar: ReactNode
  activeCount: number
}

/**
 * Bottom filter dock for mobile list pages: the inline data-table toolbar is
 * moved into a panel above the dock so the list keeps its vertical space.
 */
export function MobileFilterDock({
  toolbar,
  activeCount,
}: MobileFilterDockProps) {
  const { t } = useTranslation()
  const [open, setOpen] = useState(false)

  useEffect(() => {
    if (!open) return
    const handleKeyDown = (event: KeyboardEvent) => {
      if (event.key === 'Escape') setOpen(false)
    }
    window.addEventListener('keydown', handleKeyDown)
    return () => window.removeEventListener('keydown', handleKeyDown)
  }, [open])

  return createPortal(
    <div
      className='pointer-events-none fixed inset-x-0 bottom-[calc(0.5rem+env(safe-area-inset-bottom))] z-40 flex justify-center px-3'
      style={{ '--mobile-list-clearance': '4rem' } as CSSProperties}
    >
      {open && (
        <button
          type='button'
          tabIndex={-1}
          className='pointer-events-auto fixed inset-0 cursor-default bg-black/30 backdrop-blur-[1px]'
          aria-label={t('Close')}
          onClick={() => setOpen(false)}
        />
      )}
      <div className='pointer-events-auto relative w-full max-w-[calc(100vw-1.5rem)]'>
        {open && (
          <div className='border-border/60 bg-[var(--float-surface)] absolute right-0 bottom-[calc(100%+0.5rem)] left-0 max-h-[74svh] overflow-y-auto overscroll-contain rounded-xl border p-3 shadow-2xl'>
            <div className='mb-2 flex items-center justify-between gap-2'>
              <span className='text-sm font-medium'>{t('Filter')}</span>
              <Button
                type='button'
                variant='ghost'
                size='icon-sm'
                aria-label={t('Close')}
                onClick={() => setOpen(false)}
              >
                <X className='size-4' />
              </Button>
            </div>
            {toolbar}
          </div>
        )}
        <div className='flex justify-center'>
          <Button
            type='button'
            variant={open ? 'secondary' : 'outline'}
            className='bg-[var(--float-surface)] h-8 gap-1.5 rounded-full px-3 text-xs shadow-lg'
            aria-expanded={open}
            onClick={() => setOpen((value) => !value)}
          >
            <Filter className='size-4' />
            {t('Filter')}
            {activeCount > 0 && (
              <span className='bg-primary text-primary-foreground flex min-w-5 items-center justify-center rounded-full px-1.5 text-[11px] leading-5'>
                {activeCount}
              </span>
            )}
          </Button>
        </div>
      </div>
    </div>,
    document.body
  )
}