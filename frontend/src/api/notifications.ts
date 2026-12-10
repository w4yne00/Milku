import { get, post, del } from '@/utils/request'

const enc = encodeURIComponent

export type NotificationKind =
  | 'automation.succeeded'
  | 'automation.failed'
  | 'automation.awaiting_approval'
  | 'automation.paused'

export interface AppNotification {
  id: string
  kind: NotificationKind | string
  title: string
  body: string
  /** In-app route the notification opens. */
  link: string
  source_type: string
  source_id: string
  read_at: string | null
  created_at: string
}

export interface PendingNotification {
  id: string
  title: string
  kind: string
  link: string
  created_at: string
}

export interface NotificationPage {
  items: AppNotification[]
  pending: PendingNotification[]
  unread: number
  read_count: number
  next_cursor: string
}

export function listNotifications(limit = 20, cursor = '') {
  return get<{ success: boolean; data: NotificationPage }>(
    `/api/v1/notifications?limit=${limit}${cursor ? `&cursor=${enc(cursor)}` : ''}`,
  )
}

/** Removes read history only; live approvals and run records are unaffected. */
export function clearReadNotifications() {
  return del<{ success: boolean }>('/api/v1/notifications/read')
}

/** Mark history ids read; no ids marks all history. Pending work is separate. */
export function markNotificationsRead(ids: string[] = []) {
  return post<{ success: boolean }>('/api/v1/notifications/read', { ids })
}
