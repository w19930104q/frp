import { buildQueryString, http } from './http'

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

export const getAuditLogs = (params: AuditQuery = {}) => {
  return http.get<AuditPage>(
    `/api/audit-logs${buildQueryString({
      operator: params.operator || undefined,
      action: params.action || undefined,
      startTime: params.startTime,
      endTime: params.endTime,
      page: params.page,
      pageSize: params.pageSize,
    })}`,
  )
}
