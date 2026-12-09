import { http } from './http'

export interface AuditEvent {
  id: number
  time: number
  createdAt?: string
  operator: string
  action: string
  objectType?: string
  objectId?: string
  result?: string
  statusCode?: number
  ip?: string
  userAgent?: string
  detail?: Record<string, unknown>
}

export interface AuditPage {
  total: number
  page?: number
  pageSize?: number
  limit: number
  offset: number
  items: AuditEvent[]
}

export interface AuditQuery {
  operator?: string
  action?: string
  startTime?: number
  endTime?: number
  page?: number
  pageSize?: number
}

export const buildAuditQuery = (params: AuditQuery): string => {
  const query = new URLSearchParams()
  for (const [key, value] of Object.entries(params)) {
    if (value === undefined || value === null || value === '') continue
    query.append(key, String(value))
  }
  const text = query.toString()
  return text ? `?${text}` : ''
}

export const getAuditLogs = (params: AuditQuery = {}) => {
  return http.get<AuditPage>(`/api/audit-logs${buildAuditQuery(params)}`)
}
