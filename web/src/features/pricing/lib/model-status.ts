import { api } from '@/lib/api'

export type OfficialStatusProvider = {
  id: string
  name: string
  kind: 'statuspage' | 'flashduty'
  base_url: string
}

export type OfficialStatusComponent = {
  id: string
  name: string
  description?: string
  status?: string
  uptime?: number | null
}

export type OfficialStatusPoint = {
  ts: number
  availability: number | null
  status?: string
}

export type OfficialStatus = {
  provider_id: string
  provider_name: string
  component_id: string
  component_name: string
  current_status: string
  published_uptime?: number | null
  metric_type: 'incident_free_time' | string
  availability_basis: string
  series: OfficialStatusPoint[]
}

export async function getOfficialStatusProviders(): Promise<
  OfficialStatusProvider[]
> {
  const response = await api.get<{
    success: boolean
    data: OfficialStatusProvider[]
  }>('/api/model/status/providers')
  return response.data.data
}

export async function getOfficialStatusComponents(
  provider: string
): Promise<OfficialStatusComponent[]> {
  const response = await api.get<{
    success: boolean
    data: OfficialStatusComponent[]
  }>('/api/model/status/components', { params: { provider } })
  return response.data.data
}

export async function getModelOfficialStatus(
  provider: string,
  component: string,
  hours = 24
): Promise<OfficialStatus> {
  const response = await api.get<{ success: boolean; data: OfficialStatus }>(
    '/api/model/status',
    { params: { provider, component, hours } }
  )
  return response.data.data
}
