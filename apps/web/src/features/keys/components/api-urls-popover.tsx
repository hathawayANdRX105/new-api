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
import { Check, ChevronDown, Copy, Server } from 'lucide-react'
import { useMemo } from 'react'
import { useTranslation } from 'react-i18next'

import { Button } from '@/components/ui/button'
import {
  Popover,
  PopoverContent,
  PopoverTrigger,
} from '@/components/ui/popover'
import type { SystemStatus } from '@/features/auth/types'
import { useApiInfo } from '@/features/dashboard/hooks/use-status-data'
import { useCopyToClipboard } from '@/hooks/use-copy-to-clipboard'
import { useStatus } from '@/hooks/use-status'

type ResolvedEndpoint = {
  url: string
  description: string
}

function resolveServerAddress(status: SystemStatus | null) {
  const configuredAddress =
    status?.server_address ??
    status?.serverAddress ??
    status?.data?.server_address ??
    status?.data?.serverAddress

  return typeof configuredAddress === 'string' && configuredAddress
    ? configuredAddress
    : window.location.origin
}

function joinRoute(base: string, route: string): string {
  if (!route) return base
  if (/^https?:\/\//i.test(route)) return route.replace(/\/+$/, '')
  const normalizedRoute = route.startsWith('/') ? route : `/${route}`
  return `${base}${normalizedRoute}`.replace(/\/+$/, '')
}

/**
 * Lists every API address published by the console and the routes configured
 * for it, so the key page can show multiple URLs without taking list space.
 * Each entry is a copy capsule: clicking it copies the URL, the icon turns
 * green, and it falls back to the normal icon once the copy state resets.
 */
export function ApiUrlsPopover() {
  const { t } = useTranslation()
  const { status } = useStatus()
  const { items } = useApiInfo()
  const { copiedText, copyToClipboard } = useCopyToClipboard({ notify: false })

  const endpoints = useMemo<ResolvedEndpoint[]>(() => {
    const base = resolveServerAddress(status).replace(/\/+$/, '')
    const seen = new Set<string>()
    const resolved: ResolvedEndpoint[] = []

    const push = (url: string, description: string) => {
      const trimmed = url.replace(/\/+$/, '')
      if (!trimmed || seen.has(trimmed)) return
      seen.add(trimmed)
      resolved.push({ url: trimmed, description })
    }

    push(base, t('Default'))

    for (const info of items) {
      if (!info?.url) continue
      push(
        joinRoute(info.url.replace(/\/+$/, ''), info.route),
        info.description || info.route
      )
    }

    return resolved
  }, [items, status, t])

  return (
    <Popover>
      <PopoverTrigger
        render={
          <Button
            variant='outline'
            size='sm'
            className='h-8 w-fit gap-1.5 self-start'
          />
        }
      >
        <Server />
        <span>{t('API Addresses')}</span>
        <span className='bg-muted text-muted-foreground rounded-md px-1.5 py-0.5 text-[11px] tabular-nums'>
          {endpoints.length}
        </span>
        <ChevronDown className='opacity-60' />
      </PopoverTrigger>
      <PopoverContent
        align='start'
        className='w-80 max-w-[calc(100vw-2rem)] p-2'
      >
        <div className='flex flex-col gap-1'>
          {endpoints.map((endpoint) => {
            const isCopied = copiedText === endpoint.url

            return (
              <Button
                key={endpoint.url}
                data-api-url={endpoint.url}
                variant='outline'
                size='sm'
                onClick={() => void copyToClipboard(endpoint.url)}
                aria-label={
                  isCopied
                    ? t('Copied')
                    : `${t('Copy to clipboard')}: ${endpoint.url}`
                }
                className='h-auto min-h-8 w-full justify-start gap-2 rounded-lg py-1.5 pr-2 pl-2.5'
              >
                <span className='flex min-w-0 flex-col items-start'>
                  <span className='truncate font-mono text-xs'>
                    {endpoint.url}
                  </span>
                  {endpoint.description && (
                    <span className='text-muted-foreground truncate text-[11px]'>
                      {endpoint.description}
                    </span>
                  )}
                </span>
                {isCopied ? (
                  <Check className='text-success' data-icon='inline-end' />
                ) : (
                  <Copy data-icon='inline-end' />
                )}
              </Button>
            )
          })}
        </div>
      </PopoverContent>
    </Popover>
  )
}
