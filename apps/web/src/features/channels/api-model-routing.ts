import { api } from '@/lib/api'

export interface ModelRoutingView {
  model: string
  priority: number
  weight: number
  priority_override: boolean
  weight_override: boolean
}

export interface ModelRoutingResponse {
  channel_id: number
  priority: number
  weight: number
  models: ModelRoutingView[]
}

export interface ModelRoutingUpdate {
  channel_id: number
  model: string
  priority?: number | null
  weight?: number | null
}

export async function getModelRouting(channelId: number): Promise<ModelRoutingResponse> {
  const res = await api.get('/api/channel/model_routing', {
    params: { channel_id: channelId },
  })
  return res.data.data
}

export async function updateModelRouting(data: ModelRoutingUpdate): Promise<void> {
  await api.put('/api/channel/model_routing', data)
}

export async function deleteModelRouting(channelId: number, model: string): Promise<void> {
  await api.delete('/api/channel/model_routing', {
    params: { channel_id: channelId, model },
  })
}
