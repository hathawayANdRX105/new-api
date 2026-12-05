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
  ConfirmPaymentComplianceResponse,
  GeoipDatabaseStatusResponse,
  FetchUpstreamRatiosRequest,
  LogCleanupTask,
  ManualUpstreamPriceListResponse,
  ManualUpstreamPriceUpsertRequest,
  ManualUpstreamPriceUpsertResponse,
  PriceFluctuationResponse,
  PricingAnalysisRequest,
  PricingAnalysisResponse,
  SystemOptionsResponse,
  SystemTaskListResponse,
  SystemTaskResponse,
  SMTPPoolStatusResponse,
  UpdateOptionRequest,
  UpdateOptionResponse,
  UpstreamChannelsResponse,
  UpstreamRatiosResponse,
} from './types'

export async function getSystemOptions() {
  const res = await api.get<SystemOptionsResponse>('/api/option/')
  return res.data
}

export async function updateSystemOption(request: UpdateOptionRequest) {
  const res = await api.put<UpdateOptionResponse>(
    '/api/option/',
    request,
    // The caller reports the outcome itself: a settings form saves several
    // keys at once and must show one message for the batch, not one per key.
    { skipBusinessError: true } as Record<string, unknown>
  )
  return res.data
}

export async function confirmPaymentCompliance() {
  const res = await api.post<ConfirmPaymentComplianceResponse>(
    '/api/option/payment_compliance',
    { confirmed: true }
  )
  return res.data
}

export async function startLogCleanupTask(targetTimestamp: number) {
  const res = await api.post<SystemTaskResponse<LogCleanupTask>>(
    '/api/system-task/log-cleanup',
    null,
    {
      params: { target_timestamp: targetTimestamp },
    }
  )
  return res.data
}

export async function getCurrentLogCleanupTask() {
  const res = await api.get<SystemTaskResponse<LogCleanupTask | null>>(
    '/api/system-task/current',
    {
      params: { type: 'log_cleanup' },
    }
  )
  return res.data
}

export async function getSystemTask(taskId: string) {
  const res = await api.get<SystemTaskResponse<LogCleanupTask>>(
    `/api/system-task/${taskId}`
  )
  return res.data
}

export async function listSystemTasks(limit = 20) {
  const res = await api.get<SystemTaskListResponse>('/api/system-task/list', {
    params: { limit },
  })
  return res.data
}

export async function resetModelRatios() {
  const res = await api.post<UpdateOptionResponse>(
    '/api/option/rest_model_ratio'
  )
  return res.data
}

export async function getUpstreamChannels() {
  const res = await api.get<UpstreamChannelsResponse>(
    '/api/ratio_sync/channels'
  )
  return res.data
}

export async function fetchUpstreamRatios(request: FetchUpstreamRatiosRequest) {
  const res = await api.post<UpstreamRatiosResponse>(
    '/api/ratio_sync/fetch',
    request
  )
  return res.data
}

export async function fetchPricingAnalysis(request: PricingAnalysisRequest) {
  const res = await api.post<PricingAnalysisResponse>(
    '/api/ratio_sync/analysis',
    request
  )
  return res.data
}

export async function getPriceFluctuations(thresholdPct: number) {
  const res = await api.get<PriceFluctuationResponse>(
    '/api/ratio_sync/fluctuation',
    { params: { threshold_pct: thresholdPct } }
  )
  return res.data
}

export async function getManualUpstreamPrices(channelId: number) {
  const res = await api.get<ManualUpstreamPriceListResponse>(
    '/api/ratio_sync/manual',
    { params: { channel_id: channelId } }
  )
  return res.data
}

export async function upsertManualUpstreamPrice(
  request: ManualUpstreamPriceUpsertRequest
) {
  const res = await api.put<ManualUpstreamPriceUpsertResponse>(
    '/api/ratio_sync/manual',
    request
  )
  return res.data
}

export async function deleteManualUpstreamPrice(
  channelId: number,
  modelName: string
) {
  const res = await api.delete<{ success: boolean; message?: string }>(
    '/api/ratio_sync/manual',
    { params: { channel_id: channelId, model_name: modelName } }
  )
  return res.data
}

export async function getGeoipDatabaseStatus() {
  const res = await api.get<GeoipDatabaseStatusResponse>('/api/geoip/database')
  return res.data
}

export async function getSMTPPoolStatus() {
  const res = await api.get<SMTPPoolStatusResponse>(
    '/api/option/smtp_pool_status'
  )
  return res.data
}

export async function updateGeoipDatabase() {
  const res = await api.post<GeoipDatabaseStatusResponse>(
    '/api/geoip/database/update'
  )
  return res.data
}
