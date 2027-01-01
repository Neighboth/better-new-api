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

export type TicketStatus = 'open' | 'answered' | 'waiting_user' | 'closed'
export type TicketPriority = 'low' | 'normal' | 'high' | 'urgent'
export type TicketCategory =
  | 'billing'
  | 'technical'
  | 'account'
  | 'feature_request'
  | 'other'

export interface Ticket {
  id: number
  user_id: number
  title: string
  category: TicketCategory
  priority: TicketPriority
  status: TicketStatus
  last_reply_at: number
  created_at: number
  updated_at: number
  user_name?: string
  user_email?: string
  guest_session_key?: string
  guest_contact?: string
  client_ip?: string
  user_role?: number
  oauth_identities?: Array<{
    provider: string
    provider_user_id: string
    username?: string
  }>
  is_live_support?: boolean
  is_claimed?: boolean
  assigned_admin_id?: number
  human_connected?: boolean
  is_guest?: boolean
  rating?: number
}

export interface TicketMessage {
  id: number
  ticket_id: number
  user_id: number
  is_admin: boolean
  is_system?: boolean
  ai_model?: string
  ai_model_display_name?: string
  content: string
  attachments?: string
  created_at: number
  user_name?: string
  user_email?: string
  user_role?: number
}

export interface TicketAttachmentItem {
  id: string
  filename: string
  url: string
  mime_type: string
  size: number
  kind: 'image' | 'video' | 'audio' | 'file'
}

export interface TicketReplyTemplate {
  id: number
  admin_user_id: number
  title: string
  content: string
  created_at: number
  updated_at: number
}

export interface TicketConfig {
  enabled: boolean
  live_support_enabled: boolean
  notify_admin_on_new_ticket: boolean
  notify_user_on_reply: boolean
  media_max_global_gb?: number
  media_max_per_ticket_mb?: number
  guest_daily_create_limit?: number
  authenticated_daily_create_limit?: number
  create_cooldown_seconds?: number
}

export interface CreateTicketInput {
  title: string
  category: TicketCategory
  priority: TicketPriority
  content: string
  attachments?: string
}

export interface TicketListResponse {
  items: Ticket[]
  total: number
}

export interface TicketPresenceAttachment {
  name?: string
  kind?: string
  size?: number
  preview?: string
}

export interface TicketPresence {
  page?: string
  widget_open?: boolean
  draft?: string
  attachments?: TicketPresenceAttachment[]
  attachments_count?: number
  is_typing?: boolean
  updated_at?: number
}

export interface TicketDetailResponse {
  ticket: Ticket
  messages: TicketMessage[]
  is_typing?: boolean
  tool_activity?: string
  user_presence?: TicketPresence
}

export interface TicketPresencePayload {
  page: string
  widget_open: boolean
  draft: string
  attachments?: TicketPresenceAttachment[]
  attachments_count?: number
  is_typing: boolean
}
