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
import { Check, ChevronsUpDown } from 'lucide-react'
import * as React from 'react'
import { createPortal } from 'react-dom'
import { useTranslation } from 'react-i18next'

import { Input } from '@/components/ui/input'
import { cn } from '@/lib/utils'

export type ComboboxInputOption = {
  value: string
  label: string
  description?: string
  icon?: React.ReactNode
}

const ITEM_HEIGHT = 44
const LIST_MAX_HEIGHT = 224

interface ComboboxInputProps {
  options: ComboboxInputOption[]
  value?: string
  onValueChange: (value: string) => void
  placeholder?: string
  emptyText?: string
  className?: string
  id?: string
  allowCustomValue?: boolean
  openOnFocus?: boolean
}

export function ComboboxInput({
  options,
  value = '',
  onValueChange,
  placeholder,
  emptyText = 'No option found.',
  className,
  id,
  allowCustomValue = false,
  openOnFocus = true,
}: ComboboxInputProps) {
  const { t } = useTranslation()
  const [open, setOpen] = React.useState(false)
  const [searchValue, setSearchValue] = React.useState('')
  const [highlightedIndex, setHighlightedIndex] = React.useState(-1)
  const [scrollTop, setScrollTop] = React.useState(0)
  const [dropdownStyle, setDropdownStyle] = React.useState<React.CSSProperties>()
  const [listMaxHeight, setListMaxHeight] = React.useState(LIST_MAX_HEIGHT)
  const containerRef = React.useRef<HTMLDivElement>(null)
  const inputRef = React.useRef<HTMLInputElement>(null)
  const listRef = React.useRef<HTMLDivElement>(null)
  const pointerFocusRef = React.useRef(false)

  // The dropdown is portalled so it is not clipped by an ancestor scroll
  // container (the alias dialog scrolls); anchor it to the input and follow
  // the anchor every frame so inner-container scrolling cannot leave it behind.
  React.useLayoutEffect(() => {
    if (!open) return
    setScrollTop(0)
    let frame = 0
    let lastKey = ''
    const place = () => {
      const rect = inputRef.current?.getBoundingClientRect()
      if (!rect) return
      if (rect.bottom < 8 || rect.top > window.innerHeight - 8) {
        setOpen(false)
        return
      }
      const width = Math.min(Math.max(rect.width, 320), window.innerWidth - 16)
      const spaceBelow = window.innerHeight - rect.bottom - 8
      const spaceAbove = rect.top - 8
      const placeBelow = spaceBelow >= Math.min(LIST_MAX_HEIGHT, spaceAbove)
      const maxListHeight = Math.max(
        96,
        Math.min(LIST_MAX_HEIGHT, placeBelow ? spaceBelow : spaceAbove)
      )
      const next: React.CSSProperties = {
        position: 'fixed',
        left: Math.min(rect.left, window.innerWidth - width - 8),
        width,
        ...(placeBelow
          ? { top: rect.bottom + 4 }
          : { bottom: window.innerHeight - rect.top + 4 }),
      }
      const key = `${next.top}|${next.bottom}|${next.left}|${next.width}|${maxListHeight}`
      if (key !== lastKey) {
        lastKey = key
        setDropdownStyle(next)
        setListMaxHeight(maxListHeight)
      }
      frame = requestAnimationFrame(place)
    }
    place()
    return () => cancelAnimationFrame(frame)
  }, [open])

  const selectedOption = React.useMemo(
    () => options.find((option) => option.value === value),
    [options, value]
  )
  const displayValue = open ? searchValue : (selectedOption?.label ?? value)

  const filteredOptions = React.useMemo(() => {
    if (!searchValue.trim()) return options
    const search = searchValue.toLowerCase().trim()
    return options.filter(
      (option) =>
        option.label.toLowerCase().includes(search) ||
        option.value.toLowerCase().includes(search)
    )
  }, [options, searchValue])

  // Reset highlight and scroll when filtered options change
  React.useEffect(() => {
    setHighlightedIndex(-1)
    setScrollTop(0)
    if (listRef.current) listRef.current.scrollTop = 0
  }, [filteredOptions])

  // Handle click outside to close
  React.useEffect(() => {
    if (!open) return

    const handleClickOutside = (e: MouseEvent) => {
      const target = e.target as Node
      if (
        containerRef.current &&
        !containerRef.current.contains(target) &&
        !listRef.current?.contains(target)
      ) {
        setOpen(false)
        setSearchValue('')
      }
    }

    document.addEventListener('mousedown', handleClickOutside)
    return () => document.removeEventListener('mousedown', handleClickOutside)
  }, [open])

  const handleSelect = (selectedValue: string) => {
    onValueChange(selectedValue)
    setOpen(false)
    setSearchValue('')
    inputRef.current?.focus()
  }

  const handleKeyDown = (e: React.KeyboardEvent<HTMLInputElement>) => {
    if (!open && (e.key === 'ArrowDown' || e.key === 'ArrowUp')) {
      setOpen(true)
      return
    }

    if (!open) return

    switch (e.key) {
      case 'ArrowDown':
        e.preventDefault()
        setHighlightedIndex((prev) =>
          prev < filteredOptions.length - 1 ? prev + 1 : 0
        )
        break
      case 'ArrowUp':
        e.preventDefault()
        setHighlightedIndex((prev) =>
          prev > 0 ? prev - 1 : filteredOptions.length - 1
        )
        break
      case 'Enter':
        e.preventDefault()
        if (highlightedIndex >= 0 && filteredOptions[highlightedIndex]) {
          handleSelect(filteredOptions[highlightedIndex].value)
        } else if (allowCustomValue && searchValue.trim()) {
          handleSelect(searchValue.trim())
        } else {
          // No highlighted option, just close the dropdown and keep current value
          setOpen(false)
          setSearchValue('')
        }
        break
      case 'Escape':
        e.preventDefault()
        setOpen(false)
        setSearchValue('')
        break
    }
  }

  // Scroll the highlighted item into view (virtual list: compute offsets)
  React.useEffect(() => {
    const list = listRef.current
    if (highlightedIndex < 0 || !list) return
    const itemTop = highlightedIndex * ITEM_HEIGHT
    const itemBottom = itemTop + ITEM_HEIGHT
    if (itemTop < list.scrollTop) list.scrollTop = itemTop
    else if (itemBottom > list.scrollTop + list.clientHeight) {
      list.scrollTop = itemBottom - list.clientHeight
    }
  }, [highlightedIndex])

  const overscan = 3
  const startIndex = Math.max(0, Math.floor(scrollTop / ITEM_HEIGHT) - overscan)
  const endIndex = Math.min(
    filteredOptions.length,
    Math.ceil((scrollTop + LIST_MAX_HEIGHT) / ITEM_HEIGHT) + overscan
  )
  const visibleOptions = filteredOptions.slice(startIndex, endIndex)

  const showDropdown =
    open &&
    (filteredOptions.length > 0 || (allowCustomValue && searchValue.trim()))

  return (
    <div ref={containerRef} className='relative'>
      <Input
        ref={inputRef}
        id={id}
        type='text'
        role='combobox'
        aria-expanded={open}
        aria-haspopup='listbox'
        aria-autocomplete='list'
        autoComplete='off'
        placeholder={placeholder ?? t('Select or type...')}
        value={displayValue}
        onChange={(e) => {
          const nextValue = e.target.value
          setSearchValue(nextValue)
          if (allowCustomValue) {
            onValueChange(nextValue)
          }
          if (!open) setOpen(true)
        }}
        onPointerDown={() => {
          pointerFocusRef.current = true
          if (document.activeElement === inputRef.current && !open) {
            setOpen(true)
          }
        }}
        onFocus={() => {
          setSearchValue(allowCustomValue && !selectedOption ? value : '')
          if (openOnFocus || pointerFocusRef.current) {
            setOpen(true)
          }
          pointerFocusRef.current = false
        }}
        onKeyDown={handleKeyDown}
        className={cn('pr-9', className)}
      />
      <ChevronsUpDown className='pointer-events-none absolute top-1/2 right-3 size-4 shrink-0 -translate-y-1/2 opacity-50' />

      {showDropdown &&
        createPortal(
          <div
            ref={listRef}
            data-slot='combobox-content'
            style={dropdownStyle}
            className='bg-[var(--float-surface)] text-popover-foreground z-100 rounded-md border shadow-md'
          >
          {filteredOptions.length > 0 ? (
            <ul
              role='listbox'
              ref={listRef}
              onScroll={(event) => setScrollTop(event.currentTarget.scrollTop)}
              style={{ maxHeight: listMaxHeight }}
              className='overflow-y-auto p-1'
            >
              {startIndex > 0 && (
                <li aria-hidden style={{ height: startIndex * ITEM_HEIGHT }} />
              )}
              {visibleOptions.map((option, index) => {
                const optionIndex = startIndex + index
                return (
                  <li
                    key={option.value}
                    role='option'
                    aria-selected={value === option.value}
                    data-highlighted={optionIndex === highlightedIndex}
                    style={{ height: ITEM_HEIGHT }}
                    className={cn(
                      'relative flex cursor-pointer items-center gap-2 rounded-sm px-2 select-none',
                      optionIndex === highlightedIndex &&
                        'bg-accent text-accent-foreground',
                      value === option.value && 'font-medium'
                    )}
                    onMouseEnter={() => setHighlightedIndex(optionIndex)}
                    onMouseDown={(e) => {
                      e.preventDefault() // Prevent blur
                      handleSelect(option.value)
                    }}
                  >
                    <Check
                      className={cn(
                        'size-4 shrink-0',
                        value === option.value ? 'opacity-100' : 'opacity-0'
                      )}
                    />
                    {option.icon && <span>{option.icon}</span>}
                    <span className='flex min-w-0 flex-col'>
                      <span className='truncate text-sm leading-5'>{option.label}</span>
                      {option.description && (
                        <span className='text-muted-foreground truncate text-xs leading-4'>
                          {option.description}
                        </span>
                      )}
                    </span>
                  </li>
                )
              })}
              {endIndex < filteredOptions.length && (
                <li
                  aria-hidden
                  style={{ height: (filteredOptions.length - endIndex) * ITEM_HEIGHT }}
                />
              )}
            </ul>
          ) : (
            <div className='px-2 py-6 text-center text-sm'>
              {t(emptyText)}
              {allowCustomValue && searchValue.trim() && (
                <div className='text-muted-foreground mt-1 text-xs'>
                  {t('Press Enter to use "{{value}}"', {
                    value: searchValue.trim(),
                  })}
                </div>
              )}
            </div>
          )}
          </div>,
          document.body
        )}
    </div>
  )
}
