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
import { useEffect, useRef, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { ArrowDown, ArrowUp } from 'lucide-react'

import { Main } from '@/components/layout'
import { Button } from '@/components/ui/button'
import { PageFooterProvider } from '@/components/layout/components/page-footer'
import { Tabs, TabsContent } from '@/components/ui/tabs'
import { ModelPricingSection } from '@/features/system-settings/models/model-pricing-section'
import type { RatioTabId } from '@/features/system-settings/models/ratio-settings-card'
import { SettingsPageProvider } from '@/features/system-settings/components/settings-page-context'
import {
  hasPermission,
  ADMIN_PERMISSION_ACTIONS,
  ADMIN_PERMISSION_RESOURCES,
} from '@/lib/admin-permissions'
import { cn } from '@/lib/utils'
import { useAuthStore } from '@/stores/auth-store'

import { ChannelCreateTab } from './components/channel-create-tab'
import { ChannelListTab } from './components/channel-list-tab'
import { ChannelsDialogs } from './components/channels-dialogs'
import { ChannelsPrimaryButtons } from './components/channels-primary-buttons'
import {
  ChannelsProvider,
  useChannels,
  type ChannelsPageTab,
} from './components/channels-provider'

// 定价的三个视图在页签行里各占一格，cardTab 决定 RatioSettingsCard 只渲染
// 哪一块内容（单页签时它自带的分页器会自动消失）。
const PRICING_TABS: {
  id: ChannelsPageTab
  labelKey: string
  cardTab: RatioTabId
}[] = [
  { id: 'pricing-tools', labelKey: 'Tool prices', cardTab: 'tool-prices' },
]

function channelTabClass(active: boolean) {
  return cn(
    'inline-flex items-center justify-center rounded-md border px-3 py-1 text-sm font-medium transition-colors disabled:opacity-50',
    active
      ? 'bg-background text-foreground border-input shadow-sm'
      : 'bg-transparent text-muted-foreground hover:bg-muted'
  )
}

function ChannelsContent() {
  const { t } = useTranslation()
  const { pageTab, setPageTab, setCurrentRow } = useChannels()
  const currentUser = useAuthStore((state) => state.auth.user)
  const canCreateChannel = hasPermission(
    currentUser,
    ADMIN_PERMISSION_RESOURCES.CHANNEL,
    ADMIN_PERMISSION_ACTIONS.SENSITIVE_WRITE
  )
  const canEditModelPricing = hasPermission(
    currentUser,
    ADMIN_PERMISSION_RESOURCES.SYSTEM,
    ADMIN_PERMISSION_ACTIONS.SETTINGS
  )
  const [footerContainer, setFooterContainer] = useState<HTMLDivElement | null>(
    null
  )
  const [createActionsContainer, setCreateActionsContainer] =
    useState<HTMLDivElement | null>(null)
  const [pricingActionsContainer, setPricingActionsContainer] =
    useState<HTMLDivElement | null>(null)
  const scrollAnchorRef = useRef<HTMLElement | null>(null)
  const createScrollContainerRef = useRef<HTMLDivElement | null>(null)

  useEffect(() => {
    if (pageTab !== 'create') return

    const frameId = requestAnimationFrame(() => {
      createScrollContainerRef.current?.focus({ preventScroll: true })
    })

    return () => cancelAnimationFrame(frameId)
  }, [pageTab])

  const scrollContent = (toTop: boolean) => {
    let node: HTMLElement | null = scrollAnchorRef.current
    while (node) {
      const style = getComputedStyle(node)
      if (
        /(auto|scroll)/.test(style.overflowY) &&
        node.scrollHeight > node.clientHeight
      ) {
        break
      }
      node = node.parentElement
    }
    const target: Element =
      node ?? document.scrollingElement ?? document.documentElement
    target.scrollTo({ top: toTop ? 0 : target.scrollHeight, behavior: 'smooth' })
  }

  return (
    <>
      {/*
        定价面板复用系统设置的表单组件：操作按钮通过 portal 挂到标题栏，
        面板自身的小标题由 suppressSectionHeader 隐掉（页签已经标明了是哪个视图）。
      */}
      <SettingsPageProvider
        actionsContainer={pricingActionsContainer}
        suppressSectionHeader
      >
        <PageFooterProvider container={footerContainer}>
          <Main>
            <Tabs
              value={pageTab}
              onValueChange={(value) => {
                const next = value as ChannelsPageTab
                if (next === 'create') setCurrentRow(null)
                setPageTab(next)
              }}
              className='flex h-full min-h-0 flex-col'
            >
              <header ref={scrollAnchorRef} className='shrink-0 space-y-2 px-3 pt-3 pb-3 sm:px-4 sm:pt-5'>
                {/* 标题行：标题 + 页签 + 当前页签的操作按钮（窄屏自动换行） */}
                <div className='flex flex-wrap items-center gap-3'>
                  <h1 className='shrink-0 text-xl font-semibold tracking-tight sm:text-2xl'>
                    {t('Channel Management')}
                  </h1>
                  <div className='flex flex-wrap items-center gap-2'>
                  <button
                    type='button'
                    role='tab'
                    aria-selected={pageTab === 'create'}
                    disabled={!canCreateChannel}
                    onClick={() => {
                      setCurrentRow(null)
                      setPageTab('create')
                    }}
                    className={channelTabClass(pageTab === 'create')}
                  >
                    <span className='sm:hidden'>{t('Create')}</span>
                    <span className='hidden sm:inline'>{t('Create Channel')}</span>
                  </button>
                  <button
                    type='button'
                    role='tab'
                    aria-selected={pageTab === 'channels'}
                    onClick={() => setPageTab('channels')}
                    className={channelTabClass(pageTab === 'channels')}
                  >
                    {t('Channels')}
                  </button>
                  {canEditModelPricing
                    ? PRICING_TABS.map((tab) => (
                        <button
                          key={tab.id}
                          type='button'
                          role='tab'
                          aria-selected={pageTab === tab.id}
                          onClick={() => setPageTab(tab.id)}
                          className={channelTabClass(pageTab === tab.id)}
                        >
                          {t(tab.labelKey)}
                        </button>
                      ))
                    : null}
                </div>
                  <div className='ml-auto flex shrink-0 flex-wrap items-center justify-end gap-2'>
                    <div
                      className={cn(
                        'flex items-center',
                        pageTab === 'channels' ? '' : 'hidden'
                      )}
                    >
                      <ChannelsPrimaryButtons />
                    </div>
                    {/*
                      定价与创建表单的操作按钮通过 portal 挂到这一行：
                      和标题同一行，空间不足时在行内换行。
                    */}
                    <div
                      ref={setPricingActionsContainer}
                      className={cn(
                        'flex flex-wrap items-center justify-end gap-2',
                        pageTab.startsWith('pricing-') ? '' : 'hidden'
                      )}
                    />
                    <div
                      ref={setCreateActionsContainer}
                      className={cn(
                        'flex flex-wrap items-center justify-end gap-2',
                        pageTab === 'create' ? '' : 'hidden'
                      )}
                    />
                  </div>
                </div>
              </header>

              <div
                ref={createScrollContainerRef}
                className={
                  pageTab === 'create'
                    ? 'flex min-h-0 flex-1 flex-col overflow-y-auto overflow-x-hidden px-3 pt-1 pb-4 sm:px-4 sm:pt-1.5 md:pb-4'
                    : 'flex min-h-0 flex-1 flex-col overflow-hidden px-3 pt-1 pb-3 sm:px-4 sm:pt-1.5 sm:pb-4'
                }
                tabIndex={pageTab === 'create' ? -1 : undefined}
              >
                <TabsContent
                  value='create'
                  keepMounted
                  className='m-0 flex min-h-full flex-col data-hidden:hidden'
                >
                  <ChannelCreateTab
                    actionsContainer={createActionsContainer}
                    active={pageTab === 'create'}
                  />
                </TabsContent>

                <TabsContent
                  value='channels'
                  keepMounted
                  className='m-0 flex h-full min-h-0 flex-1 flex-col overflow-hidden data-hidden:hidden'
                >
                  <ChannelListTab />
                </TabsContent>

                {canEditModelPricing
                  ? PRICING_TABS.map((tab) => (
                      <TabsContent
                        key={tab.id}
                        value={tab.id}
                        className='m-0 flex min-h-0 flex-1 flex-col overflow-hidden data-hidden:hidden'
                      >
                        <div className='flex min-h-0 flex-1 flex-col overflow-y-auto overflow-x-hidden px-1 pt-1 pb-4 sm:px-1.5 sm:pt-1.5'>
                          <ModelPricingSection tabs={[tab.cardTab]} />
                        </div>
                      </TabsContent>
                    ))
                  : null}
              </div>

              <div
                ref={setFooterContainer}
                className='bg-header-surface shrink-0 border-t px-3 py-2.5 empty:hidden sm:px-4 md:py-3'
                hidden={pageTab !== 'channels'}
              />
            </Tabs>
            <div className='fixed right-4 bottom-6 z-40 flex flex-col gap-1'>
              <Button
                type='button'
                variant='outline'
                size='icon-sm'
                className='bg-[var(--float-surface)] shadow-md'
                aria-label={t('Back to top')}
                onClick={() => scrollContent(true)}
              >
                <ArrowUp className='size-4' />
              </Button>
              <Button
                type='button'
                variant='outline'
                size='icon-sm'
                className='bg-[var(--float-surface)] shadow-md'
                aria-label={t('Back to bottom')}
                onClick={() => scrollContent(false)}
              >
                <ArrowDown className='size-4' />
              </Button>
            </div>
          </Main>
        </PageFooterProvider>
      </SettingsPageProvider>

      <ChannelsDialogs />
    </>
  )
}

export function Channels() {
  return (
    <ChannelsProvider>
      <ChannelsContent />
    </ChannelsProvider>
  )
}
