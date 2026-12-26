export interface TicketTemplateContext {
  username?: string
  userId?: number
  email?: string
  ticketId?: number
}

/**
 * Fills the supported placeholders of an administrator's reply template with
 * the ticket's reader details. Unknown placeholders stay untouched so a typo is
 * visible in the editor instead of silently disappearing.
 */
export function renderTicketTemplate(
  content: string,
  context: TicketTemplateContext
): string {
  return content
    .replaceAll('{username}', context.username ?? '')
    .replaceAll('{user_id}', context.userId ? String(context.userId) : '')
    .replaceAll('{email}', context.email ?? '')
    .replaceAll('{ticket_id}', context.ticketId ? String(context.ticketId) : '')
}
