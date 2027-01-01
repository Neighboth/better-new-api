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
  CreateTicketInput,
  Ticket,
  TicketAttachmentItem,
  TicketConfig,
  TicketDetailResponse,
  TicketListResponse,
  TicketMessage,
  TicketPresencePayload,
  TicketReplyTemplate,
} from './types'

export interface ApiResponse<T = unknown> {
  success: boolean
  message?: string
  data: T
}

function getClientTimezoneHeaders(): Record<string, string> {
  const headers: Record<string, string> = {}
  try {
    const tz = Intl.DateTimeFormat().resolvedOptions().timeZone
    if (tz) headers['X-Client-Timezone'] = tz
    headers['X-Client-Tz-Offset'] = String(new Date().getTimezoneOffset())
  } catch {
    // ignore
  }
  return headers
}

export async function getTicketConfig(): Promise<ApiResponse<TicketConfig>> {
  const res = await api.get<ApiResponse<TicketConfig>>('/api/ticket/config', {
    skipErrorHandler: true,
  })
  return res.data
}

export async function getUserTickets(params: {
  page?: number
  pageSize?: number
  status?: string
  search?: string
  liveSupport?: boolean
}): Promise<ApiResponse<TicketListResponse>> {
  const res = await api.get<ApiResponse<TicketListResponse>>('/api/ticket', {
    params: {
      page: params.page ?? 1,
      page_size: params.pageSize ?? 20,
      status: params.status,
      search: params.search,
      live_support: params.liveSupport ? 'true' : undefined,
    },
    headers: getClientTimezoneHeaders(),
    skipErrorHandler: true,
    skipBusinessError: true,
  })
  return res.data
}

export async function createTicket(
  data: CreateTicketInput,
  options?: {
    silent?: boolean
    turnstile?: string
    captcha_provider?: string
  }
): Promise<ApiResponse<Ticket>> {
  const headers = getClientTimezoneHeaders()
  if (options?.turnstile) headers['X-Captcha-Token'] = options.turnstile
  if (options?.captcha_provider) {
    headers['X-Captcha-Provider'] = options.captcha_provider
  }
  const res = await api.post<ApiResponse<Ticket>>('/api/ticket', data, {
    headers,
    skipErrorHandler: options?.silent,
  })
  return res.data
}

export async function getTicketDetail(
  id: number,
  options?: { silent?: boolean }
): Promise<ApiResponse<TicketDetailResponse>> {
  const res = await api.get<ApiResponse<TicketDetailResponse>>(
    `/api/ticket/${id}`,
    {
      headers: getClientTimezoneHeaders(),
      skipErrorHandler: options?.silent,
      skipBusinessError: options?.silent,
    }
  )
  return res.data
}

export async function addTicketMessage(
  ticketId: number,
  content: string,
  attachments?: string,
  options?: { silent?: boolean }
): Promise<ApiResponse<TicketMessage>> {
  const res = await api.post<ApiResponse<TicketMessage>>(
    `/api/ticket/${ticketId}/message`,
    {
      content,
      attachments,
    },
    {
      headers: getClientTimezoneHeaders(),
      skipErrorHandler: options?.silent,
    }
  )
  return res.data
}

export async function uploadTicketMedia(
  ticketId: number,
  files: File[],
  options?: { silent?: boolean }
): Promise<ApiResponse<TicketAttachmentItem[]>> {
  const form = new FormData()
  for (const file of files) {
    form.append('files', file)
  }
  const res = await api.post<ApiResponse<TicketAttachmentItem[]>>(
    `/api/ticket/${ticketId}/upload`,
    form,
    {
      headers: {
        'Content-Type': 'multipart/form-data',
        ...getClientTimezoneHeaders(),
      },
      skipErrorHandler: options?.silent,
    }
  )
  return res.data
}

export async function setTicketPresence(
  ticketId: number,
  payload: TicketPresencePayload
): Promise<ApiResponse<void>> {
  const res = await api.post<ApiResponse<void>>(
    `/api/ticket/${ticketId}/presence`,
    payload,
    { skipErrorHandler: true, skipBusinessError: true }
  )
  return res.data
}

export async function closeTicket(id: number): Promise<ApiResponse<void>> {
  const res = await api.put<ApiResponse<void>>(`/api/ticket/${id}/close`)
  return res.data
}

// Admin APIs

export async function adminAddTicketMessage(
  ticketId: number,
  content: string,
  attachments?: string
): Promise<ApiResponse<TicketMessage>> {
  const res = await api.post<ApiResponse<TicketMessage>>(
    `/api/admin/ticket/${ticketId}/message`,
    {
      content,
      attachments,
    }
  )
  return res.data
}

export async function adminSetTicketTyping(
  ticketId: number,
  isTyping: boolean
): Promise<ApiResponse<void>> {
  const res = await api.post<ApiResponse<void>>(
    `/api/admin/ticket/${ticketId}/typing`,
    { is_typing: isTyping },
    { skipErrorHandler: true }
  )
  return res.data
}

export async function adminGetAllTickets(
  params: {
    page?: number
    pageSize?: number
    status?: string
    category?: string
    priority?: string
    search?: string
  },
  options?: { silent?: boolean; signal?: AbortSignal }
): Promise<ApiResponse<TicketListResponse>> {
  const res = await api.get<ApiResponse<TicketListResponse>>(
    '/api/admin/ticket',
    {
      ...(options?.signal ? { signal: options.signal } : {}),
      ...(options?.silent
        ? { skipErrorHandler: true, skipBusinessError: true }
        : {}),
      params: {
        page: params.page ?? 1,
        page_size: params.pageSize ?? 20,
        status: params.status,
        category: params.category,
        priority: params.priority,
        search: params.search,
      },
    }
  )
  return res.data
}

export async function adminUpdateTicket(
  id: number,
  data: { status?: string; priority?: string }
): Promise<ApiResponse<void>> {
  const res = await api.put<ApiResponse<void>>(`/api/admin/ticket/${id}`, data)
  return res.data
}

export async function adminDeleteTicket(
  id: number
): Promise<ApiResponse<void>> {
  const res = await api.delete<ApiResponse<void>>(`/api/admin/ticket/${id}`)
  return res.data
}

export async function adminPermanentDeleteTicket(
  id: number
): Promise<ApiResponse<void>> {
  const res = await api.delete<ApiResponse<void>>(
    `/api/admin/ticket/${id}/permanent`
  )
  return res.data
}

export async function adminBulkDeleteTickets(
  ids: number[]
): Promise<ApiResponse<{ deleted: number }>> {
  const res = await api.post<ApiResponse<{ deleted: number }>>(
    '/api/admin/ticket/bulk-delete',
    { ids }
  )
  return res.data
}

export async function adminBulkUpdateTicketStatus(
  ids: number[],
  status: string
): Promise<ApiResponse<{ updated: number }>> {
  const res = await api.post<ApiResponse<{ updated: number }>>(
    '/api/admin/ticket/bulk-status',
    { ids, status }
  )
  return res.data
}

export async function rateTicket(
  ticketId: number,
  rating: number
): Promise<ApiResponse<{ rating: number }>> {
  const res = await api.post<ApiResponse<{ rating: number }>>(
    `/api/ticket/${ticketId}/rate`,
    { rating }
  )
  return res.data
}

export async function rateGuestTicket(
  sessionKey: string,
  rating: number
): Promise<ApiResponse<{ rating: number }>> {
  const res = await api.post<ApiResponse<{ rating: number }>>(
    `/api/ticket/guest/${encodeURIComponent(sessionKey)}/rate`,
    { rating }
  )
  return res.data
}

export async function adminListTicketTemplates(): Promise<
  ApiResponse<TicketReplyTemplate[]>
> {
  const res = await api.get<ApiResponse<TicketReplyTemplate[]>>(
    '/api/admin/ticket-templates'
  )
  return res.data
}

export async function adminCreateTicketTemplate(
  title: string,
  content: string
): Promise<ApiResponse<TicketReplyTemplate>> {
  const res = await api.post<ApiResponse<TicketReplyTemplate>>(
    '/api/admin/ticket-templates',
    { title, content }
  )
  return res.data
}

export async function adminUpdateTicketTemplate(
  id: number,
  title: string,
  content: string
): Promise<ApiResponse<TicketReplyTemplate>> {
  const res = await api.put<ApiResponse<TicketReplyTemplate>>(
    `/api/admin/ticket-templates/${id}`,
    { title, content }
  )
  return res.data
}

export async function adminDeleteTicketTemplate(
  id: number
): Promise<ApiResponse<void>> {
  const res = await api.delete<ApiResponse<void>>(
    `/api/admin/ticket-templates/${id}`
  )
  return res.data
}

export async function downloadTicketTranscript(id: number): Promise<void> {
  const res = await api.get(`/api/ticket/${id}/transcript`, {
    responseType: 'blob',
  })
  const blob = new Blob([res.data], { type: 'text/markdown;charset=utf-8' })
  const url = window.URL.createObjectURL(blob)
  const a = document.createElement('a')
  a.href = url
  a.download = `ticket-${id}-transcript.md`
  document.body.appendChild(a)
  a.click()
  document.body.removeChild(a)
  window.URL.revokeObjectURL(url)
}

// Guest Ticket APIs (always skipErrorHandler so live support renders errors inline only)
export interface GuestTicketResponse {
  ticket: Ticket
  messages: TicketMessage[]
  is_typing?: boolean
  tool_activity?: string
}

export async function createGuestTicket(data: {
  contact: string
  content: string
  turnstile?: string
  captcha_provider?: string
}): Promise<ApiResponse<Ticket>> {
  const headers = getClientTimezoneHeaders()
  if (data.turnstile) headers['X-Captcha-Token'] = data.turnstile
  if (data.captcha_provider) {
    headers['X-Captcha-Provider'] = data.captcha_provider
  }
  const res = await api.post<ApiResponse<Ticket>>(
    '/api/ticket/guest',
    {
      contact: data.contact,
      content: data.content,
    },
    {
      headers,
      skipErrorHandler: true,
    }
  )
  return res.data
}

export async function getGuestTicket(
  sessionKey: string
): Promise<ApiResponse<GuestTicketResponse>> {
  const res = await api.get<ApiResponse<GuestTicketResponse>>(
    `/api/ticket/guest/${encodeURIComponent(sessionKey)}`,
    {
      headers: getClientTimezoneHeaders(),
      skipErrorHandler: true,
      skipBusinessError: true,
    }
  )
  return res.data
}

export async function setGuestTicketPresence(
  sessionKey: string,
  payload: TicketPresencePayload
): Promise<ApiResponse<void>> {
  const res = await api.post<ApiResponse<void>>(
    `/api/ticket/guest/${encodeURIComponent(sessionKey)}/presence`,
    payload,
    { skipErrorHandler: true, skipBusinessError: true }
  )
  return res.data
}

export async function addGuestTicketMessage(
  sessionKey: string,
  content: string,
  attachments?: string
): Promise<ApiResponse<TicketMessage>> {
  const res = await api.post<ApiResponse<TicketMessage>>(
    `/api/ticket/guest/${encodeURIComponent(sessionKey)}/message`,
    { content, attachments },
    {
      headers: getClientTimezoneHeaders(),
      skipErrorHandler: true,
    }
  )
  return res.data
}

export async function uploadGuestTicketMedia(
  sessionKey: string,
  files: File[]
): Promise<ApiResponse<TicketAttachmentItem[]>> {
  const form = new FormData()
  for (const file of files) {
    form.append('files', file)
  }
  const res = await api.post<ApiResponse<TicketAttachmentItem[]>>(
    `/api/ticket/guest/${encodeURIComponent(sessionKey)}/upload`,
    form,
    {
      headers: {
        'Content-Type': 'multipart/form-data',
        ...getClientTimezoneHeaders(),
      },
      skipErrorHandler: true,
    }
  )
  return res.data
}

export async function downloadGuestTicketTranscript(
  sessionKey: string
): Promise<void> {
  const res = await api.get(
    `/api/ticket/guest/${encodeURIComponent(sessionKey)}/transcript`,
    {
      responseType: 'blob',
      skipErrorHandler: true,
    }
  )
  const blob = new Blob([res.data], { type: 'text/markdown;charset=utf-8' })
  const url = window.URL.createObjectURL(blob)
  const a = document.createElement('a')
  a.href = url
  a.download = `guest-ticket-transcript.md`
  document.body.appendChild(a)
  a.click()
  document.body.removeChild(a)
  window.URL.revokeObjectURL(url)
}

export async function claimTicket(
  ticketId: number
): Promise<{ success: boolean; data?: Ticket; message?: string }> {
  const res = await api.post(`/api/ticket/${ticketId}/claim`)
  return res.data
}

export async function connectHumanSupport(
  ticketId: number,
  options?: { silent?: boolean }
): Promise<{ success: boolean; data?: Ticket; message?: string }> {
  const res = await api.post(
    `/api/ticket/${ticketId}/connect-human`,
    { ticket_id: ticketId },
    {
      headers: getClientTimezoneHeaders(),
      skipErrorHandler: options?.silent ?? true,
    }
  )
  return res.data
}

export async function connectHumanSupportGuest(
  sessionKey: string
): Promise<{ success: boolean; data?: Ticket; message?: string }> {
  const res = await api.post(
    `/api/ticket/guest/${encodeURIComponent(sessionKey)}/connect-human`,
    { session_key: sessionKey },
    {
      headers: getClientTimezoneHeaders(),
      skipErrorHandler: true,
    }
  )
  return res.data
}
