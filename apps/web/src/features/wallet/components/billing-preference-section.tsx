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
import { RefreshCw } from 'lucide-react'
import { useTranslation } from 'react-i18next'

import { dotColorMap, textColorMap } from '@/components/status-badge'
import { Button } from '@/components/ui/button'
import { ToggleGroup, ToggleGroupItem } from '@/components/ui/toggle-group'
import { cn } from '@/lib/utils'

interface BillingPreferenceSectionProps {
  billingPreference: string
  activeCount: number
  totalCount: number
  refreshing: boolean
  onPreferenceChange: (preference: string) => void
  onRefresh: () => void
}

// ---------------------------------------------------------------------------
// Preference labels
// ---------------------------------------------------------------------------

function getBillingPreferenceLabel(
  preference: string,
  t: (key: string) => string
): string {
  switch (preference) {
    case 'subscription_first':
      return t('Subscription First')
    case 'wallet_first':
      return t('Wallet First')
    case 'subscription_only':
      return t('Subscription Only')
    case 'wallet_only':
      return t('Wallet Only')
    default:
      return preference
  }
}

export function BillingPreferenceSection(props: BillingPreferenceSectionProps) {
  const { t } = useTranslation()

  // ---------------------------------------------------------------------------
  // Derived state
  // ---------------------------------------------------------------------------
  // The saved preference can point at subscriptions while none are active; the
  // UI then shows the wallet fallback as the effective choice instead of
  // letting the user save a preference the backend cannot honour.

  const hasActive = props.activeCount > 0
  const expiredCount = props.totalCount - props.activeCount
  const disablePref = !hasActive
  const isSubPref =
    props.billingPreference === 'subscription_first' ||
    props.billingPreference === 'subscription_only'
  const displayPref =
    disablePref && isSubPref ? 'wallet_first' : props.billingPreference

  // ---------------------------------------------------------------------------
  // Render
  // ---------------------------------------------------------------------------

  return (
    <>
      <div className='flex flex-wrap items-center justify-between gap-2.5 sm:gap-3'>
        <div className='flex min-w-0 flex-wrap items-center gap-2'>
          <span className='text-sm font-medium'>{t('My Subscriptions')}</span>
          <span className='flex items-center gap-1.5 text-xs font-medium'>
            <span
              className={cn(
                'size-1.5 shrink-0 rounded-full',
                hasActive ? dotColorMap.success : dotColorMap.neutral
              )}
              aria-hidden='true'
            />
            {hasActive ? (
              <span className={cn(textColorMap.success)}>
                {props.activeCount} {t('active')}
              </span>
            ) : (
              <span className='text-muted-foreground'>{t('No Active')}</span>
            )}
            {expiredCount > 0 && (
              <>
                <span className='text-muted-foreground/30'>·</span>
                <span className='text-muted-foreground'>
                  {expiredCount} {t('expired')}
                </span>
              </>
            )}
          </span>
        </div>
        <div className='flex w-full items-center gap-2 sm:w-auto'>
          <ToggleGroup
            value={[displayPref]}
            onValueChange={(value) => {
              const next = value.find((item) => item !== displayPref)
              if (next) props.onPreferenceChange(next)
            }}
            aria-label={t('Payment Priority')}
            variant='outline'
            size='sm'
            spacing={2}
            // Mobile stays a 2x2 grid; from `sm` up the group becomes a single
            // row. `sm:flex` is required because the base `flex` is overridden
            // by the mobile `grid`, and `flex-row` alone would be a no-op while
            // the display is still grid.
            className='grid w-full grid-cols-2 gap-1.5 sm:flex sm:w-auto sm:flex-none sm:flex-row'
          >
            <ToggleGroupItem
              value='subscription_first'
              disabled={disablePref}
              className='text-xs'
            >
              {getBillingPreferenceLabel('subscription_first', t)}
              {disablePref ? ` (${t('No Active')})` : ''}
            </ToggleGroupItem>
            <ToggleGroupItem value='wallet_first' className='text-xs'>
              {getBillingPreferenceLabel('wallet_first', t)}
            </ToggleGroupItem>
            <ToggleGroupItem
              value='subscription_only'
              disabled={disablePref}
              className='text-xs'
            >
              {getBillingPreferenceLabel('subscription_only', t)}
              {disablePref ? ` (${t('No Active')})` : ''}
            </ToggleGroupItem>
            <ToggleGroupItem value='wallet_only' className='text-xs'>
              {getBillingPreferenceLabel('wallet_only', t)}
            </ToggleGroupItem>
          </ToggleGroup>
          <Button
            variant='ghost'
            size='icon'
            className='h-8 w-8'
            onClick={props.onRefresh}
            disabled={props.refreshing}
          >
            <RefreshCw
              className={`h-3.5 w-3.5 ${props.refreshing ? 'animate-spin' : ''}`}
            />
          </Button>
        </div>
      </div>

      {disablePref && isSubPref && (
        <p className='text-muted-foreground mt-2 text-xs'>
          {t(
            'Preference saved as {{pref}}, but no active subscription. Wallet will be used automatically.',
            {
              pref:
                props.billingPreference === 'subscription_only'
                  ? t('Subscription Only')
                  : t('Subscription First'),
            }
          )}
        </p>
      )}
    </>
  )
}