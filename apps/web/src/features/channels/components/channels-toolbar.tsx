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
import type { Table } from '@tanstack/react-table'
import { Eye, EyeOff } from 'lucide-react'
import {
  memo,
  type ChangeEvent,
  type CompositionEvent,
  type ReactNode,
} from 'react'
import { useTranslation } from 'react-i18next'

import {
  DataTableToolbar,
  DataTableViewModeToggle,
  type DataTableViewMode,
} from '@/components/data-table'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import {
  Tooltip,
  TooltipContent,
  TooltipTrigger,
} from '@/components/ui/tooltip'

import { CHANNEL_STATUS_OPTIONS } from '../constants'
import type { Channel } from '../types'

type FilterOption = {
  label: string
  value: string
  iconNode?: ReactNode
  count?: number
  rawLabel?: boolean
}

type ChannelsToolbarProps = {
  table: Table<Channel>
  modelFilterInput: string
  onModelFilterInputChange: (event: ChangeEvent<HTMLInputElement>) => void
  onModelFilterCompositionStart: () => void
  onModelFilterCompositionEnd: (
    event: CompositionEvent<HTMLInputElement>,
  ) => void
  onResetModelFilter: () => void
  sensitiveVisible: boolean
  onToggleSensitive: () => void
  typeFilterOptions: FilterOption[]
  groupFilterOptions: FilterOption[]
  viewMode: DataTableViewMode
  onViewModeChange: (mode: DataTableViewMode) => void
}

/**
 * Filter/search toolbar for the channels list. Extracted from the table
 * component so the same node can be rendered inline on desktop and inside the
 * mobile filter dock without rebuilding the element tree on every render.
 */
export const ChannelsToolbar = memo(function ChannelsToolbar({
  table,
  modelFilterInput,
  onModelFilterInputChange,
  onModelFilterCompositionStart,
  onModelFilterCompositionEnd,
  onResetModelFilter,
  sensitiveVisible,
  onToggleSensitive,
  typeFilterOptions,
  groupFilterOptions,
  viewMode,
  onViewModeChange,
}: ChannelsToolbarProps) {
  const { t } = useTranslation()

  return (
    <DataTableToolbar
      table={table}
      searchPlaceholder={t('Filter by name, ID, or key...')}
      searchDebounceMs={500}
      onReset={onResetModelFilter}
      additionalSearch={
        <Input
          placeholder={t('Filter by model...')}
          value={modelFilterInput}
          onChange={onModelFilterInputChange}
          onCompositionStart={onModelFilterCompositionStart}
          onCompositionEnd={onModelFilterCompositionEnd}
          className='w-full sm:w-[150px] lg:w-[180px]'
        />
      }
      filters={[
        {
          columnId: 'status',
          title: t('Status'),
          options: [...CHANNEL_STATUS_OPTIONS],
          singleSelect: true,
        },
        {
          columnId: 'type',
          title: t('Type'),
          options: typeFilterOptions,
          singleSelect: true,
        },
        {
          columnId: 'group',
          title: t('Group'),
          options: groupFilterOptions,
          singleSelect: true,
        },
      ]}
      preActions={
        <Tooltip>
          <TooltipTrigger
            render={
              <Button
                variant='ghost'
                size='icon'
                onClick={onToggleSensitive}
                aria-label={sensitiveVisible ? t('Hide') : t('Show')}
                className='text-muted-foreground hover:text-foreground size-8'
              />
            }
          >
            {sensitiveVisible ? <Eye /> : <EyeOff />}
          </TooltipTrigger>
          <TooltipContent>
            {sensitiveVisible ? t('Hide') : t('Show')}
          </TooltipContent>
        </Tooltip>
      }
      viewToggle={
        <DataTableViewModeToggle value={viewMode} onChange={onViewModeChange} />
      }
    />
  )
})