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
import { api } from '@/lib/api'

import type {
  ApiKey,
  ApiResponse,
  GetAllApiKeysResponse,
  GetApiKeysParams,
  GetApiKeysResponse,
  ApiKeyFormData,
  TokenAutoGroupsConfig,
} from './types'

// ============================================================================
// API Key Management
// ============================================================================

// Get paginated API keys list
export async function getApiKeys(
  params: GetApiKeysParams = {}
): Promise<GetApiKeysResponse> {
  const { p = 1, size = 10 } = params
  const res = await api.get(`/api/token/?p=${p}&size=${size}`)
  return res.data
}

const API_KEYS_PAGE_SIZE = 100
const MAX_API_KEYS_PAGES = 200
const PAGE_FETCH_CONCURRENCY = 8

// Load every API key page so the key page can render the full list without a
// pager. The server still paginates; the first page reveals the total, and
// the remaining pages are independent so they are fetched concurrently (a
// bounded number at a time). Repeated ids are dropped. Beyond 200 pages
// (20 000 keys) it reports failure instead of looping forever.
export async function getAllApiKeys(): Promise<GetAllApiKeysResponse> {
  const seenIds = new Set<number>()
  const items: ApiKey[] = []

  const collect = (pageItems: ApiKey[]) => {
    for (const item of pageItems) {
      if (seenIds.has(item.id)) continue
      seenIds.add(item.id)
      items.push(item)
    }
  }

  const first = await getApiKeys({ p: 1, size: API_KEYS_PAGE_SIZE })
  if (!first.success || !first.data) {
    return {
      success: false,
      message: first.message,
      data: { items, total: 0 },
    }
  }

  const expectedTotal = first.data.total
  if (expectedTotal < 0) {
    return { success: false, data: { items, total: 0 } }
  }

  collect(first.data.items ?? [])

  const pageCount = Math.min(
    Math.ceil(expectedTotal / API_KEYS_PAGE_SIZE),
    MAX_API_KEYS_PAGES
  )

  for (let start = 2; start <= pageCount; start += PAGE_FETCH_CONCURRENCY) {
    const batch = Array.from(
      { length: Math.min(PAGE_FETCH_CONCURRENCY, pageCount - start + 1) },
      (_, index) => start + index
    )
    const results = await Promise.all(
      batch.map((page) => getApiKeys({ p: page, size: API_KEYS_PAGE_SIZE }))
    )

    for (const result of results) {
      if (!result.success || !result.data) {
        return {
          success: false,
          message: result.message,
          data: { items, total: items.length },
        }
      }
      collect(result.data.items ?? [])
    }
  }

  return { success: true, data: { items, total: expectedTotal } }
}

// Get single API key by ID
export async function getApiKey(id: number): Promise<ApiResponse<ApiKey>> {
  const res = await api.get(`/api/token/${id}`)
  return res.data
}

// Get the current user's global Auto order and the per-token selection limit.
export async function getTokenAutoGroups(): Promise<
  ApiResponse<TokenAutoGroupsConfig>
> {
  const res = await api.get('/api/token/auto-groups')
  return res.data
}

// Create a new API key
export async function createApiKey(
  data: ApiKeyFormData
): Promise<ApiResponse<ApiKey>> {
  const res = await api.post('/api/token/', data)
  return res.data
}

// Update an existing API key
export async function updateApiKey(
  data: ApiKeyFormData & { id: number }
): Promise<ApiResponse<ApiKey>> {
  const res = await api.put('/api/token/', data)
  return res.data
}

// Delete a single API key
export async function deleteApiKey(id: number): Promise<ApiResponse> {
  const res = await api.delete(`/api/token/${id}/`)
  return res.data
}

// Update API key status (enable/disable)
export async function updateApiKeyStatus(
  id: number,
  status: number
): Promise<ApiResponse<ApiKey>> {
  const res = await api.put('/api/token/?status_only=true', { id, status })
  return res.data
}

// Fetch the real (unmasked) key for a token by ID
export async function fetchTokenKey(
  id: number
): Promise<{ success: boolean; message?: string; data?: { key: string } }> {
  const res = await api.post(`/api/token/${id}/key`)
  return res.data
}
