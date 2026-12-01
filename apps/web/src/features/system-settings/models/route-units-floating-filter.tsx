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
import { useEffect, useLayoutEffect, useMemo, useRef, useState } from 'react'
import { createPortal } from 'react-dom'
import { Eraser, Filter, RefreshCw, Search, Tag, X } from 'lucide-react'
import { useTranslation } from 'react-i18next'

import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { cn } from '@/lib/utils'

export type RouteUnitsChannelOption = {
  channelId: number
  name: string
}

type FilterOption = {
  value: string
  label: string
  meta?: string
}

type FilterPanelProps = {
  title: string
  search: string
  onSearchChange: (value: string) => void
  placeholder: string
  options: FilterOption[]
  selectedValues: Set<string>
  onToggle: (value: string) => void
  onClear: () => void
  onClose: () => void
}

type RouteUnitsFloatingFilterProps = {
  active: boolean
  aliasSearch: string
  onAliasSearchChange: (value: string) => void
  aliases: string[]
  selectedAliases: Set<string>
  onToggleAlias: (alias: string) => void
  onClearAliases: () => void
  channelSearch: string
  onChannelSearchChange: (value: string) => void
  channels: RouteUnitsChannelOption[]
  selectedChannelIds: Set<number>
  onToggleChannel: (channelId: number) => void
  onClearChannels: () => void
  onRefresh: () => void
  loading: boolean
}

type FilterPanelId = 'aliases' | 'channels' | null

const FILTER_OPTION_ROW_HEIGHT = 34
const FILTER_OPTION_OVERSCAN = 4
const FILTER_OPTION_COLUMNS = 2

function RouteUnitsFilterOptionGrid({
  options,
  selectedValues,
  onToggle,
  resetKey,
}: {
  options: FilterOption[]
  selectedValues: Set<string>
  onToggle: (value: string) => void
  resetKey: string
}) {
  const scrollRef = useRef<HTMLDivElement>(null)
  const [scrollTop, setScrollTop] = useState(0)
  const [viewportHeight, setViewportHeight] = useState(320)

  useLayoutEffect(() => {
    const element = scrollRef.current
    if (!element) return
    const updateHeight = () => setViewportHeight(element.clientHeight)
    updateHeight()
    if (typeof ResizeObserver === 'undefined') return
    const observer = new ResizeObserver(updateHeight)
    observer.observe(element)
    return () => observer.disconnect()
  }, [])

  useEffect(() => {
    setScrollTop(0)
    scrollRef.current?.scrollTo({ top: 0 })
  }, [resetKey])

  const rowCount = Math.ceil(options.length / FILTER_OPTION_COLUMNS)
  const startRow = Math.max(
    0,
    Math.floor(scrollTop / FILTER_OPTION_ROW_HEIGHT) - FILTER_OPTION_OVERSCAN,
  )
  const endRow = Math.min(
    rowCount,
    Math.ceil(
      (scrollTop + viewportHeight) / FILTER_OPTION_ROW_HEIGHT,
    ) + FILTER_OPTION_OVERSCAN,
  )
  const rows = []
  for (let row = startRow; row < endRow; row += 1) {
    const rowOptions = options.slice(
      row * FILTER_OPTION_COLUMNS,
      (row + 1) * FILTER_OPTION_COLUMNS,
    )
    rows.push(
      <div
        key={row}
        className='grid grid-cols-2 gap-1.5'
        style={{
          position: 'absolute',
          top: row * FILTER_OPTION_ROW_HEIGHT,
          left: 0,
          right: 0,
          height: FILTER_OPTION_ROW_HEIGHT,
        }}
      >
        {rowOptions.map((option) => {
          const active = selectedValues.has(option.value)
          return (
            <Button
              key={option.value}
              type='button'
              size='sm'
              variant={active ? 'default' : 'outline'}
              aria-pressed={active}
              onClick={() => onToggle(option.value)}
              className='h-7 w-full min-w-0 justify-start px-2 text-xs'
            >
              <span className='truncate'>{option.label}</span>
              {option.meta && (
                <span className='text-muted-foreground ml-0.5 shrink-0 font-mono text-[10px]'>
                  {option.meta}
                </span>
              )}
            </Button>
          )
        })}
      </div>,
    )
  }

  return (
    <div
      ref={scrollRef}
      className='mt-2 overflow-y-auto pr-1'
      style={{ height: Math.min(320, rowCount * FILTER_OPTION_ROW_HEIGHT) }}
      onScroll={(event) => setScrollTop(event.currentTarget.scrollTop)}
    >
      <div
        className='relative'
        style={{ height: rowCount * FILTER_OPTION_ROW_HEIGHT }}
      >
        {rows}
      </div>
    </div>
  )
}

function RouteUnitsFilterPanel({
  title,
  search,
  onSearchChange,
  placeholder,
  options,
  selectedValues,
  onToggle,
  onClear,
  onClose,
}: FilterPanelProps) {
  const { t } = useTranslation()
  const query = search.trim().toLowerCase()
  const visibleOptions = options.filter((option) => {
    if (!query) return true
    return (
      option.label.toLowerCase().includes(query) ||
      option.meta?.toLowerCase().includes(query)
    )
  })

  return (
    <div
      role='dialog'
      aria-label={title}
      className='border-border/60 bg-[var(--float-surface)] absolute bottom-[calc(100%+0.5rem)] left-1/2 max-h-[78svh] w-[calc(100vw-1.5rem)] -translate-x-1/2 overflow-y-auto rounded-lg border p-2.5 shadow-2xl sm:w-[28rem]'
    >
      <div className='flex items-center justify-between gap-3 px-1'>
        <div className='min-w-0'>
          <div className='text-sm font-medium'>{title}</div>
          <div className='text-muted-foreground text-xs'>
            {selectedValues.size > 0
              ? t('{{count}} selected', { count: selectedValues.size })
              : t('All')}
          </div>
        </div>
        <Button
          type='button'
          variant='ghost'
          size='icon-sm'
          aria-label={t('Close')}
          onClick={onClose}
        >
          <X className='size-4' />
        </Button>
      </div>

      <div className='mt-2 flex items-center gap-2'>
        <Input
          autoFocus
          value={search}
          onChange={(event) => onSearchChange(event.target.value)}
          placeholder={placeholder}
          aria-label={title}
          leadingIcon={<Search className='size-4' />}
          className='h-9 flex-1 text-base md:text-sm'
        />
        <Button
          type='button'
          variant='ghost'
          size='icon-sm'
          aria-label={t('Clear')}
          disabled={!search}
          onClick={() => onSearchChange('')}
        >
          <Eraser className='size-4' />
        </Button>
      </div>

      <Button
        type='button'
        size='sm'
        variant={selectedValues.size === 0 ? 'default' : 'outline'}
        aria-pressed={selectedValues.size === 0}
        onClick={onClear}
        className='mt-2 h-7 px-2 text-xs'
      >
        {t('All')}
      </Button>
      {visibleOptions.length > 0 ? (
        <RouteUnitsFilterOptionGrid
          options={visibleOptions}
          selectedValues={selectedValues}
          onToggle={onToggle}
          resetKey={search}
        />
      ) : (
        <span className='text-muted-foreground py-2 text-xs'>
          {t('No matching results')}
        </span>
      )}

      <div className='mt-2 grid grid-cols-2 gap-2 border-t pt-2'>
        <Button type='button' variant='outline' onClick={onClear}>
          {t('Reset')}
        </Button>
        <Button type='button' onClick={onClose}>
          {t('Done')}
        </Button>
      </div>
    </div>
  )
}

/**
 * Viewport-level route-unit filter dock. It is rendered through a portal so it
 * stays above scrolling content and never participates in the page layout.
 */
export function RouteUnitsFloatingFilter({
  active,
  aliasSearch,
  onAliasSearchChange,
  aliases,
  selectedAliases,
  onToggleAlias,
  onClearAliases,
  channelSearch,
  onChannelSearchChange,
  channels,
  selectedChannelIds,
  onToggleChannel,
  onClearChannels,
  onRefresh,
  loading,
}: RouteUnitsFloatingFilterProps) {
  const { t } = useTranslation()
  const [panel, setPanel] = useState<FilterPanelId>(null)
  const selectedChannelValues = new Set(
    Array.from(selectedChannelIds, (channelId) => String(channelId)),
  )
  const aliasFilterOptions = useMemo(
    () => aliases.map((alias) => ({ value: alias, label: alias })),
    [aliases],
  )
  const channelFilterOptions = useMemo(
    () =>
      channels.map((channel) => ({
        value: String(channel.channelId),
        label: channel.name,
        meta: `#${channel.channelId}`,
      })),
    [channels],
  )

  useEffect(() => {
    if (!active) setPanel(null)
  }, [active])

  useEffect(() => {
    if (!panel) return
    const previousOverflow = document.body.style.overflow
    document.body.style.overflow = 'hidden'
    const handleKeyDown = (event: KeyboardEvent) => {
      if (event.key === 'Escape') setPanel(null)
    }
    window.addEventListener('keydown', handleKeyDown)
    return () => {
      document.body.style.overflow = previousOverflow
      window.removeEventListener('keydown', handleKeyDown)
    }
  }, [panel])

  if (typeof document === 'undefined' || !active) return null

  return createPortal(
    <div className='pointer-events-none fixed inset-x-0 bottom-[calc(0.5rem+env(safe-area-inset-bottom))] z-40 flex justify-center px-3'>
      {panel && (
        <button
          type='button'
          tabIndex={-1}
          data-slot='route-units-filter-scrim'
          className='pointer-events-auto fixed inset-0 cursor-default bg-white/40 backdrop-blur-[1px] dark:bg-black/50'
          aria-label={t('Close')}
          onClick={() => setPanel(null)}
        />
      )}

      <div className='pointer-events-auto relative w-auto max-w-full'>
        {panel === 'aliases' && (
          <RouteUnitsFilterPanel
            title={t('Alias')}
            search={aliasSearch}
            onSearchChange={onAliasSearchChange}
            placeholder={t('Search')}
            options={aliasFilterOptions}
            selectedValues={selectedAliases}
            onToggle={onToggleAlias}
            onClear={onClearAliases}
            onClose={() => setPanel(null)}
          />
        )}

        {panel === 'channels' && (
          <RouteUnitsFilterPanel
            title={t('Channels')}
            search={channelSearch}
            onSearchChange={onChannelSearchChange}
            placeholder={t('Filter channels')}
            options={channelFilterOptions}
            selectedValues={selectedChannelValues}
            onToggle={(value) => onToggleChannel(Number(value))}
            onClear={onClearChannels}
            onClose={() => setPanel(null)}
          />
        )}

        <div
          data-slot='route-units-filter-dock'
          className='border-border/60 bg-[var(--float-surface)] flex items-center gap-0.5 rounded-full border p-0.5 shadow-lg backdrop-blur-xl'
        >
          <Button
            type='button'
            variant={panel === 'aliases' || aliasSearch.trim() ? 'secondary' : 'ghost'}
            className='h-8 justify-center gap-1.5 rounded-full px-3 text-xs md:h-7'
            aria-label={t('Alias')}
            aria-expanded={panel === 'aliases'}
            onClick={() =>
              setPanel((value) => (value === 'aliases' ? null : 'aliases'))
            }
          >
            <Tag className='size-4 shrink-0' />
            <span className='truncate'>{t('Alias')}</span>
            {selectedAliases.size > 0 && (
              <span className='bg-primary text-primary-foreground flex min-w-5 items-center justify-center rounded-full px-1.5 text-[11px] leading-5'>
                {selectedAliases.size}
              </span>
            )}
          </Button>

          <Button
            type='button'
            variant={panel === 'channels' || channelSearch.trim() ? 'secondary' : 'ghost'}
            className='h-8 justify-center gap-1.5 rounded-full px-3 text-xs md:h-7'
            aria-label={t('Channels')}
            aria-expanded={panel === 'channels'}
            onClick={() =>
              setPanel((value) => (value === 'channels' ? null : 'channels'))
            }
          >
            <Filter className='size-4 shrink-0' />
            <span className='truncate'>{t('Channels')}</span>
            {selectedChannelIds.size > 0 && (
              <span className='bg-primary text-primary-foreground flex min-w-5 items-center justify-center rounded-full px-1.5 text-[11px] leading-5'>
                {selectedChannelIds.size}
              </span>
            )}
          </Button>

          <Button
            type='button'
            variant='ghost'
            size='icon'
            className='size-8 shrink-0 md:size-7'
            aria-label={t('Refresh')}
            disabled={loading}
            onClick={onRefresh}
          >
            <RefreshCw className={cn('size-4', loading && 'animate-spin')} />
          </Button>
        </div>
      </div>
    </div>,
    document.body
  )
}
