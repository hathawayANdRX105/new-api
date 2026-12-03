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
import { afterAll, afterEach, beforeEach, describe, test } from 'bun:test'
import assert from 'node:assert/strict'

// happy-dom 必须先装好全局，React 与 Base UI 的门户才会落在同一个 realm，
// 因此组件与 api 都在下方运行时 import。
import type { Root } from 'react-dom/client'

import { resetSharedDomWindow } from '@/test-utils/happy-dom-env'

import type { ApiKey } from '../../types'

const { act } = await import('react')
const { createRoot } = await import('react-dom/client')
const { createInstance } = await import('i18next')
const { I18nextProvider, initReactI18next } = await import('react-i18next')
const { QueryClient, QueryClientProvider } =
  await import('@tanstack/react-query')
const { TooltipProvider } = await import('@/components/ui/tooltip')
const { api } = await import('@/lib/api')
const { ApiKeysProvider } = await import('../api-keys-provider')
const { ApiKeysList } = await import('../api-keys-list')

const i18n = createInstance()
await i18n.use(initReactI18next).init({
  lng: 'en',
  resources: {
    en: {
      translation: {
        Total: 'Total',
        Quota: 'Quota',
        Models: 'Models',
        'IP Restriction': 'IP Restriction',
        Created: 'Created',
        'Last Used': 'Last Used',
        Expires: 'Expires',
        Never: 'Never',
        'Just now': 'Just now',
        'Select all': 'Select all',
        'Select row': 'Select row',
        'Copy API key': 'Copy API key',
        'Loading...': 'Loading...',
        'Copied!': 'Copied!',
        Unlimited: 'Unlimited',
        'Used:': 'Used:',
        'API key': 'API key',
      },
    },
  },
})

function buildKey(id: number, name: string): ApiKey {
  return {
    id,
    name,
    key: `masked-${id}`,
    status: 1,
    remain_quota: 100,
    used_quota: 0,
    remain_quota_display: 100,
    used_quota_display: 0,
    unlimited_quota: false,
    expired_time: -1,
    created_time: 1767225600,
    accessed_time: 0,
    group: 'default',
    auto_groups: null,
    cross_group_retry: false,
    model_limits_enabled: false,
    model_limits: '',
    allow_ips: '',
    setting: '',
  }
}

const PAGE_SIZE = 100
const TOTAL_KEYS = 150
const KEYS = Array.from({ length: TOTAL_KEYS }, (_, index) =>
  buildKey(index + 1, `key-${index + 1}`)
)

type ApiMethod = (url: string) => Promise<{ data: unknown }>
const apiClient = api as unknown as { get: ApiMethod }
const originalGet = apiClient.get

function parsePage(url: string): number {
  const parsed = new URL(url, 'http://localhost')
  return Number(parsed.searchParams.get('p'))
}

beforeEach(async () => {
  apiClient.get = async (url: string) => {
    if (url.startsWith('/api/token/?')) {
      const page = parsePage(url)
      const start = (page - 1) * PAGE_SIZE
      return {
        data: {
          success: true,
          data: {
            items: KEYS.slice(start, start + PAGE_SIZE),
            total: TOTAL_KEYS,
            page,
            page_size: PAGE_SIZE,
          },
        },
      }
    }
    if (url === '/api/user/self/groups') {
      return { data: { success: true, data: { default: { ratio: 1 } } } }
    }
    if (url === '/api/status') {
      return {
        data: { success: true, data: { server_address: 'https://x.test' } },
      }
    }
    throw new Error(`Unexpected GET ${url}`)
  }
  await resetSharedDomWindow()
})

const mountedRoots: Root[] = []

afterEach(async () => {
  for (const root of mountedRoots) {
    await act(async () => {
      root.unmount()
    })
  }
  mountedRoots.length = 0
})

afterAll(async () => {
  apiClient.get = originalGet
  await resetSharedDomWindow()
})

async function waitForCondition(
  condition: () => boolean,
  failureMessage: string
): Promise<void> {
  const deadline = Date.now() + 20_000
  while (Date.now() < deadline) {
    if (condition()) return
    await act(async () => {
      await new Promise<void>((resolve) => setTimeout(resolve, 0))
    })
  }
  assert.fail(`${failureMessage}: ${document.body.textContent?.slice(0, 400)}`)
}

describe('API key list renders every key without a pager', () => {
  test('shows keys from all server pages and no filter controls', async () => {
    const container = document.createElement('div')
    document.body.append(container)
    const root = createRoot(container)
    const queryClient = new QueryClient({
      defaults: { queries: { retry: false } },
    } as never)
    mountedRoots.push(root)

    await act(async () =>
      root.render(
        <QueryClientProvider client={queryClient}>
          <I18nextProvider i18n={i18n}>
            <TooltipProvider>
              <ApiKeysProvider>
                <ApiKeysList />
              </ApiKeysProvider>
            </TooltipProvider>
          </I18nextProvider>
        </QueryClientProvider>
      )
    )

    await act(async () =>
      waitForCondition(
        () =>
          container.querySelectorAll('[data-api-key-id]').length === TOTAL_KEYS,
        'the list did not render every key'
      )
    )

    const renderedNames = Array.from(
      container.querySelectorAll('[data-api-key-name]'),
      (node) => node.getAttribute('data-api-key-name')
    )
    assert.equal(renderedNames.length, TOTAL_KEYS)
    assert.equal(renderedNames[0], 'key-1')
    assert.equal(renderedNames[TOTAL_KEYS - 1], `key-${TOTAL_KEYS}`)

    // 分页器与筛选组件都已移除：列表没有文本筛选输入，也没有分页控件。
    assert.equal(container.querySelectorAll('input[type="text"]').length, 0)
    assert.equal(container.querySelectorAll('input[type="search"]').length, 0)
    assert.equal(
      container.querySelectorAll('[data-slot="pagination"]').length,
      0
    )
    assert.equal(
      container.querySelectorAll('[aria-label="Go to next page"]').length,
      0
    )
    assert.ok(
      container.textContent?.includes(`Total ${TOTAL_KEYS}`),
      'the list reports the total key count'
    )

    // 多选 checkbox 已移除：列表内不再有任何 checkbox。
    assert.equal(container.querySelectorAll('[data-slot="checkbox"]').length, 0)

    // 状态徽章已移除：行内不再渲染「启用」之类的状态文本。
    assert.equal(container.textContent?.includes('Enabled'), false)

    // 无限制的元信息默认隐藏；只有真的设了限制才出现。
    assert.equal(container.textContent?.includes('Models'), false)
    assert.equal(container.textContent?.includes('IP Restriction'), false)
    assert.equal(container.textContent?.includes('Expires'), false)

    // 创建时间只显示 yyyy.mm.dd 日期，不带「创建时间」标签；使用时间已删除。
    assert.equal(container.textContent?.includes('Created'), false)
    assert.equal(container.textContent?.includes('Last Used'), false)
    assert.ok(
      container.textContent?.includes('2026.01.01'),
      'the creation date is rendered as yyyy.mm.dd'
    )

    // 额度以横条呈现，位于密钥胶囊下方。
    const firstRow = container.querySelector('[data-api-key-id]')
    assert.ok(firstRow, 'the first key row is rendered')
    const progress = firstRow.querySelector('[data-slot="progress"]')
    assert.ok(progress, 'the key row shows a quota bar')
    const keyCell = firstRow.querySelector('button')
    assert.ok(keyCell, 'the key row shows the key capsule')
    assert.ok(
      keyCell.compareDocumentPosition(progress) &
        Node.DOCUMENT_POSITION_FOLLOWING,
      'the quota bar sits below the key capsule'
    )

    // 状态查询（状态栏、聊天预设）在列表渲染后异步落地，等它落定再收尾，
    // 免得 React 在测试结束后收到未包裹 act 的更新。
    await act(async () => {
      await new Promise<void>((resolve) => setTimeout(resolve, 50))
    })
  })
})
