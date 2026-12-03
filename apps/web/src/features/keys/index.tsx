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
import { useTranslation } from 'react-i18next'

import { SectionPageLayout } from '@/components/layout'
import { Card, CardContent } from '@/components/ui/card'
import { SummaryMetricCards } from '@/features/dashboard/components/ui/summary-metric-cards'
import { useSummaryMetrics } from '@/features/dashboard/hooks/use-summary-metrics'

import { ApiKeysDialogs } from './components/api-keys-dialogs'
import { ApiKeysList } from './components/api-keys-list'
import { ApiKeysPrimaryButtons } from './components/api-keys-primary-buttons'
import { ApiKeysProvider } from './components/api-keys-provider'
import { ApiUrlsPopover } from './components/api-urls-popover'

export function ApiKeys() {
  const { t } = useTranslation()
  const { items, loading } = useSummaryMetrics()

  return (
    <ApiKeysProvider>
      <SectionPageLayout fixedContent>
        <SectionPageLayout.Title>{t('Keys')}</SectionPageLayout.Title>
        <SectionPageLayout.Actions>
          <div className='flex items-center gap-2'>
            <ApiUrlsPopover />
            <ApiKeysPrimaryButtons />
          </div>
        </SectionPageLayout.Actions>
        <SectionPageLayout.Content>
          <div className='flex min-h-0 flex-1 flex-col gap-3'>
            <SummaryMetricCards items={items} loading={loading} />
            <Card className='flex min-h-0 flex-1 flex-col gap-0 py-0'>
              <CardContent className='flex min-h-0 flex-1 flex-col gap-2 p-3 sm:p-4'>
                <ApiKeysList />
              </CardContent>
            </Card>
          </div>
        </SectionPageLayout.Content>
      </SectionPageLayout>

      <ApiKeysDialogs />
    </ApiKeysProvider>
  )
}
