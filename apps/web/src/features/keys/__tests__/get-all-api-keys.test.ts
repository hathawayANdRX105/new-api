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
import { afterEach, describe, expect, test } from 'bun:test'

import { api } from '@/lib/api'

import { getAllApiKeys } from '../api'
import type { ApiKey } from '../types'

type ApiMethod = (url: string) => Promise<{ data: unknown }>
const apiClient = api as unknown as { get: ApiMethod }
const originalGet = apiClient.get

function buildKey(id: number): ApiKey {
  return {
    id,
    name: `key-${id}`,
    key: `masked-${id}`,
    status: 1,
    remain_quota: 0,
    used_quota: 0,
    unlimited_quota: true,
    expired_time: -1,
    created_time: 0,
    accessed_time: 0,
    group: '',
    auto_groups: null,
    cross_group_retry: false,
    model_limits_enabled: false,
    model_limits: '',
    allow_ips: '',
    setting: '',
  }
}

type PageRequest = { page: number; size: number }

function parsePageRequest(url: string): PageRequest {
  const parsed = new URL(url, 'http://localhost')
  return {
    page: Number(parsed.searchParams.get('p')),
    size: Number(parsed.searchParams.get('size')),
  }
}

afterEach(() => {
  apiClient.get = originalGet
})

describe('getAllApiKeys walks the server pagination', () => {
  test('returns every key across pages without duplicates', async () => {
    const keys = Array.from({ length: 150 }, (_, index) => buildKey(index + 1))
    const requestedPages: number[] = []

    apiClient.get = async (url: string) => {
      const { page, size } = parsePageRequest(url)
      requestedPages.push(page)
      const start = (page - 1) * size
      // The first page repeats a key to prove duplicates are collapsed.
      const items =
        page === 1
          ? [...keys.slice(0, size), keys[0]]
          : keys.slice(start, start + size)
      return {
        data: {
          success: true,
          data: { items, total: keys.length, page, page_size: size },
        },
      }
    }

    const result = await getAllApiKeys()

    // 契约：全部密钥各出现一次、总数正确。分页策略（每页多少、共几页）是内部
    // 实现细节，只有「同一页不会被重复请求」属于对外可见的浪费，这里守住它。
    expect(new Set(requestedPages).size).toBe(requestedPages.length)
    expect(result.success).toBe(true)
    expect(result.data?.total).toBe(150)
    expect(result.data?.items.map((item) => item.id)).toEqual(
      keys.map((key) => key.id)
    )
  })

  test('reports failure when a page request fails', async () => {
    apiClient.get = async (url: string) => {
      const { page, size } = parsePageRequest(url)
      if (page === 1) {
        return {
          data: {
            success: true,
            data: {
              items: Array.from({ length: size }, (_, index) =>
                buildKey(index + 1)
              ),
              total: 120,
              page,
              page_size: size,
            },
          },
        }
      }
      return { data: { success: false, message: 'upstream failed' } }
    }

    const result = await getAllApiKeys()

    expect(result.success).toBe(false)
    expect(result.message).toBe('upstream failed')
    expect(result.data?.items).toHaveLength(100)
  })
})
