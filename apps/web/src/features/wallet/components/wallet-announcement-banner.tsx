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
import { Megaphone } from 'lucide-react'
import { useTranslation } from 'react-i18next'

import { IconBadge } from '@/components/ui/icon-badge'

type WalletAnnouncementBannerProps = {
  title: string
  content: string
}

/**
 * Announcement banner shown above the wallet top-up card. It mirrors the
 * top-up card surface (`bg-card-surface` + ring border) so the two panels read
 * as one column instead of two differently tinted blocks. The icon and title
 * share the first row; the body starts on its own full-width row below.
 * The server already drops empty content, so an empty string renders nothing.
 */
export function WalletAnnouncementBanner({
  title,
  content,
}: WalletAnnouncementBannerProps) {
  const { t } = useTranslation()
  const text = content.trim()

  if (!text) {
    return null
  }

  return (
    <div className='bg-card-surface text-card-foreground ring-border rounded-lg px-3 py-2.5 text-sm shadow-sm ring-1 sm:px-4'>
      <div className='flex items-center gap-2.5'>
        <IconBadge tone='primary' size='sm'>
          <Megaphone />
        </IconBadge>
        <span className='font-medium'>{title.trim() || t('Announcement')}</span>
      </div>
      <div className='text-muted-foreground mt-1.5 text-sm'>{text}</div>
    </div>
  )
}
