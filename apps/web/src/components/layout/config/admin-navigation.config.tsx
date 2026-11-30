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
import {
  CreditCard,
  Layers,
  Network,
  Radio,
  ScanSearch,
  ServerCog,
  Tags,
  ShieldOff,
  Settings,
  Ticket,
  Users,
} from 'lucide-react'

import type { AuthUser } from '@/stores/auth-store'
import { ROLE } from '@/lib/roles'

export type AdminNavigationItem = {
  id: string
  labelKey: `admin.${string}`
  to: string
  params?: Record<string, string>
  search?: Record<string, unknown>
  icon: React.ElementType
  requiredRole?: number
  requiredCapability?: {
    resource: string
    action: string
  }
}

export const ADMIN_NAVIGATION: readonly AdminNavigationItem[] = [
  // 分组（原计费设置内的 Group Pricing）提升为管理组首入口。
  {
    id: 'group-pricing',
    labelKey: 'admin.groups',
    to: '/admin/system-settings/billing/group-pricing',
    icon: Layers,
    requiredCapability: { resource: 'system', action: 'settings' },
  },
  // 路由页从「模型配置」拆出，作为「管理」组入口；页面仍由 models 域渲染。
  {
    id: 'routing',
    labelKey: 'admin.routing',
    to: '/admin/system-settings/models/routing',
    icon: Network,
    requiredCapability: { resource: 'system', action: 'settings' },
  },
  { id: 'channels', labelKey: 'admin.channels', to: '/admin/channels', icon: Radio },
  // 上游价格与上游账号合为一个页面（价格对比 / 手工价格 / 上游账号三个页签），
  // 侧边栏只保留一个入口。
  {
    id: 'upstream',
    labelKey: 'admin.upstream',
    to: '/admin/upstream-prices',
    icon: Tags,
    requiredCapability: { resource: 'system', action: 'settings' },
  },
  { id: 'users', labelKey: 'admin.users', to: '/admin/users', icon: Users },
  { id: 'insights', labelKey: 'admin.insights', to: '/admin/user-insights', icon: ScanSearch },
  { id: 'redemptions', labelKey: 'admin.redemptions', to: '/admin/redemption-codes', icon: Ticket },
  { id: 'subscriptions', labelKey: 'admin.subscriptions', to: '/admin/subscriptions', icon: CreditCard },
  {
    id: 'proxy',
    labelKey: 'admin.proxy',
    to: '/admin/proxy',
    icon: Network,
    requiredRole: ROLE.SUPER_ADMIN,
  },
  {
    id: 'jailbreak',
    labelKey: 'admin.requestRules',
    to: '/admin/jailbreak',
    icon: ShieldOff,
  },
  {
    id: 'system-info',
    labelKey: 'admin.systemInfo',
    to: '/admin/system-info',
    icon: ServerCog,
    requiredRole: ROLE.SUPER_ADMIN,
  },
  {
    id: 'system-settings',
    labelKey: 'admin.systemSettings',
    to: '/admin/system-settings',
    icon: Settings,
    requiredCapability: { resource: 'system', action: 'settings' },
  },
] as const

/**
 * Resolve an admin nav entry to a concrete URL, substituting path params
 * (for example `/admin/models/$section` + `{section:'metadata'}`).
 */
export function resolveAdminNavigationUrl(item: AdminNavigationItem): string {
  if (!item.params) return item.to
  return Object.entries(item.params).reduce(
    (url, [key, value]) => url.replace(`$${key}`, value),
    item.to
  )
}

function isAdminNavigationItemVisible(
  item: AdminNavigationItem,
  user: AuthUser | null | undefined,
  hasCapability: (user: AuthUser | null | undefined, resource: string, action: string) => boolean
): boolean {
  if (!user || (item.requiredRole !== undefined && user.role < item.requiredRole)) {
    return false
  }

  return item.requiredCapability === undefined || hasCapability(
    user,
    item.requiredCapability.resource,
    item.requiredCapability.action
  )
}

export function getVisibleAdminNavigation(
  user: AuthUser | null | undefined,
  hasCapability: (user: AuthUser | null | undefined, resource: string, action: string) => boolean
): AdminNavigationItem[] {
  return ADMIN_NAVIGATION.filter((item) => isAdminNavigationItemVisible(item, user, hasCapability))
}
