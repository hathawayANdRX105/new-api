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

const { act } = await import('react')
const { createRoot } = await import('react-dom/client')
const { createInstance } = await import('i18next')
const { I18nextProvider, initReactI18next } = await import('react-i18next')
const { QueryClient, QueryClientProvider } =
  await import('@tanstack/react-query')
const { TooltipProvider } = await import('@/components/ui/tooltip')
const { api } = await import('@/lib/api')
const { ApiUrlsPopover } = await import('../api-urls-popover')

const i18n = createInstance()
await i18n.use(initReactI18next).init({
  lng: 'en',
  resources: {
    en: {
      translation: {
        'API Addresses': 'API Addresses',
        'Copy to clipboard': 'Copy to clipboard',
        'Copied!': 'Copied!',
        Default: 'Default',
      },
    },
  },
})

// happy-dom 的 clipboard 没有 writeText，复制需要边界替身；替身记录写入内容，
// 断言因此落在用户可见契约上（点胶囊复制的是完整地址）。
const clipboardWrites: string[] = []
const originalClipboard = Object.getOwnPropertyDescriptor(
  globalThis.navigator,
  'clipboard'
)
Object.defineProperty(globalThis.navigator, 'clipboard', {
  configurable: true,
  value: {
    writeText: (text: string) => {
      clipboardWrites.push(text)
      return Promise.resolve()
    },
  },
})

const SERVER_ADDRESS = 'https://gateway.example.com/'

const statusPayload = {
  success: true,
  data: {
    server_address: SERVER_ADDRESS,
    api_info_enabled: true,
    api_info: [
      {
        url: 'https://api.example.com',
        route: '/v1',
        description: 'Primary endpoint',
        color: '#1677ff',
      },
      {
        url: 'https://backup.example.com',
        route: '/v1',
        description: 'Backup endpoint',
        color: '#52c41a',
      },
    ],
  },
}

type ApiMethod = (url: string) => Promise<{ data: unknown }>
const apiClient = api as unknown as { get: ApiMethod }
const originalGet = apiClient.get

const mountedRoots: Root[] = []

function mountPopover() {
  const container = document.createElement('div')
  document.body.append(container)
  const root = createRoot(container)
  const queryClient = new QueryClient({
    defaults: { queries: { retry: false } },
  } as never)
  mountedRoots.push(root)

  return { container, root, queryClient }
}

async function waitForCondition(
  condition: () => boolean,
  failureMessage: string
): Promise<void> {
  const deadline = Date.now() + 5000
  while (Date.now() < deadline) {
    if (condition()) return
    await act(async () => {
      await new Promise<void>((resolve) => setTimeout(resolve, 0))
    })
  }
  assert.fail(`${failureMessage}: ${document.body.textContent}`)
}

function getTrigger(): HTMLButtonElement {
  const trigger = document.querySelector<HTMLButtonElement>(
    '[data-slot="popover-trigger"]'
  )
  assert.ok(trigger, 'the API address trigger is rendered')
  return trigger
}

function getEndpointCapsules(): HTMLButtonElement[] {
  return [...document.querySelectorAll<HTMLButtonElement>('[data-api-url]')]
}

beforeEach(async () => {
  clipboardWrites.length = 0
  apiClient.get = async (url: string) => {
    if (url === '/api/status') return { data: statusPayload }
    throw new Error(`Unexpected GET ${url}`)
  }
  await resetSharedDomWindow()
})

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
  if (originalClipboard) {
    Object.defineProperty(globalThis.navigator, 'clipboard', originalClipboard)
  }
  await resetSharedDomWindow()
})

describe('API address popover lists every configured URL', () => {
  test('shows the default address plus each configured route', async () => {
    const { container, root, queryClient } = mountPopover()

    await act(async () =>
      root.render(
        <QueryClientProvider client={queryClient}>
          <I18nextProvider i18n={i18n}>
            <TooltipProvider>
              <ApiUrlsPopover />
            </TooltipProvider>
          </I18nextProvider>
        </QueryClientProvider>
      )
    )

    await act(async () =>
      waitForCondition(
        () => getTrigger().textContent?.includes('3') === true,
        'the trigger did not report the resolved endpoint count'
      )
    )

    const trigger = getTrigger()
    await act(async () => {
      trigger.click()
    })

    await act(async () =>
      waitForCondition(
        () => getEndpointCapsules().length === 3,
        'the popover did not list every endpoint'
      )
    )

    const urls = getEndpointCapsules().map(
      (node) => node.getAttribute('data-api-url') ?? ''
    )
    assert.deepEqual(urls, [
      'https://gateway.example.com',
      'https://api.example.com/v1',
      'https://backup.example.com/v1',
    ])
    assert.ok(
      container.textContent?.includes('API Addresses'),
      'the trigger keeps its label'
    )
  })

  test('clicking an address copies it and shows the copied state', async () => {
    const { root, queryClient } = mountPopover()

    await act(async () =>
      root.render(
        <QueryClientProvider client={queryClient}>
          <I18nextProvider i18n={i18n}>
            <TooltipProvider>
              <ApiUrlsPopover />
            </TooltipProvider>
          </I18nextProvider>
        </QueryClientProvider>
      )
    )

    await act(async () =>
      waitForCondition(
        () => getTrigger().textContent?.includes('3') === true,
        'the trigger did not report the resolved endpoint count'
      )
    )

    await act(async () => {
      getTrigger().click()
    })

    await act(async () =>
      waitForCondition(
        () => getEndpointCapsules().length === 3,
        'the popover did not list every endpoint'
      )
    )

    const target = getEndpointCapsules()[1]
    const iconBefore = target.querySelector('svg')?.getAttribute('class')
    await act(async () => {
      target.click()
    })

    await act(async () =>
      waitForCondition(
        () => clipboardWrites.length === 1,
        'clicking the capsule did not copy the address'
      )
    )

    assert.equal(clipboardWrites[0], 'https://api.example.com/v1')
    assert.equal(
      target.getAttribute('aria-label'),
      'Copied',
      'the capsule reports the copied state'
    )
    const iconAfter = target.querySelector('svg')?.getAttribute('class')
    assert.notEqual(
      iconAfter,
      iconBefore,
      'the icon switches to the success state after copying'
    )
  })
})
