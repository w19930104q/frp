<template>
  <div class="audit-page">
    <div class="page-header">
      <div class="title-section">
        <h1 class="page-title">Audit Logs</h1>
        <p class="page-subtitle">
          Trace panel logins, proxy changes, configuration updates, and other
          management operations.
        </p>
      </div>
      <el-button :loading="loading" @click="fetchLogs">Refresh</el-button>
    </div>

    <el-card class="filter-card" shadow="never">
      <div class="filters">
        <el-input
          v-model="operator"
          class="filter-operator"
          placeholder="Operator"
          clearable
          @keyup.enter="handleSearch"
        />
        <el-select
          v-model="action"
          class="filter-action"
          placeholder="Action"
          clearable
        >
          <el-option
            v-for="option in actionOptions"
            :key="option.value"
            :label="option.label"
            :value="option.value"
          />
        </el-select>
        <el-date-picker
          v-model="startDate"
          class="filter-date"
          type="datetime"
          placeholder="Start time"
        />
        <span class="date-separator">to</span>
        <el-date-picker
          v-model="endDate"
          class="filter-date"
          type="datetime"
          placeholder="End time"
        />
        <el-button type="primary" @click="handleSearch">Search</el-button>
        <el-button @click="handleReset">Reset</el-button>
      </div>
    </el-card>

    <el-card v-loading="loading" class="table-card" shadow="never">
      <el-table :data="items" stripe class="audit-table" empty-text="No audit records">
        <el-table-column label="Time" min-width="170">
          <template #default="{ row }">
            {{ formatTime(row.time) }}
          </template>
        </el-table-column>
        <el-table-column label="Operator" min-width="120">
          <template #default="{ row }">
            {{ row.operator || '-' }}
          </template>
        </el-table-column>
        <el-table-column label="Action" min-width="180">
          <template #default="{ row }">
            <el-tag :type="actionTagType(row.action)" size="small">
              {{ actionLabel(row.action) }}
            </el-tag>
          </template>
        </el-table-column>
        <el-table-column label="Object" min-width="190">
          <template #default="{ row }">
            {{ formatObject(row) }}
          </template>
        </el-table-column>
        <el-table-column label="Result" width="110">
          <template #default="{ row }">
            <el-tag
              :type="row.result === 'failure' ? 'danger' : 'success'"
              size="small"
            >
              {{ row.result || 'success' }}
            </el-tag>
            <span v-if="row.statusCode" class="status-code">{{ row.statusCode }}</span>
          </template>
        </el-table-column>
        <el-table-column prop="ip" label="IP" min-width="130">
          <template #default="{ row }">
            {{ row.ip || '-' }}
          </template>
        </el-table-column>
        <el-table-column label="Detail" min-width="240">
          <template #default="{ row }">
            <code v-if="formatDetail(row.detail)" class="detail-code">
              {{ formatDetail(row.detail) }}
            </code>
            <span v-else>-</span>
          </template>
        </el-table-column>
      </el-table>

      <div class="pagination">
        <el-pagination
          :current-page="page"
          :page-size="pageSize"
          :page-sizes="[20, 50, 100, 200]"
          :total="total"
          layout="total, sizes, prev, pager, next"
          @current-change="handlePageChange"
          @size-change="handleSizeChange"
        />
      </div>
    </el-card>
  </div>
</template>

<script setup lang="ts">
import { onMounted, ref } from 'vue'
import { ElMessage } from 'element-plus'
import { getAuditLogs, type AuditEvent } from '@/api/audit'

const operator = ref('')
const action = ref('')
const startDate = ref<Date | null>(null)
const endDate = ref<Date | null>(null)
const page = ref(1)
const pageSize = ref(100)
const total = ref(0)
const items = ref<AuditEvent[]>([])
const loading = ref(false)

const actionOptions = [
  { value: 'login', label: 'Login' },
  { value: 'login_failed', label: 'Login failed' },
  { value: 'proxy.create', label: 'Create proxy' },
  { value: 'proxy.update', label: 'Update proxy' },
  { value: 'proxy.delete', label: 'Delete proxy' },
  { value: 'proxy.enable', label: 'Enable proxy' },
  { value: 'proxy.disable', label: 'Disable proxy' },
  { value: 'config.update', label: 'Update config' },
  { value: 'config.reload', label: 'Reload config' },
  { value: 'client.stop', label: 'Stop client' },
  { value: 'visitor.create', label: 'Create visitor' },
  { value: 'visitor.update', label: 'Update visitor' },
  { value: 'visitor.delete', label: 'Delete visitor' },
  { value: 'system.prune', label: 'Prune system data' },
]

const actionLabels: Record<string, string> = Object.fromEntries(
  actionOptions.map((option) => [option.value, option.label]),
)

const actionLabel = (value: string): string => actionLabels[value] || value

const actionTagType = (value: string): 'success' | 'warning' | 'danger' | 'info' => {
  if (value.includes('delete') || value.includes('failed')) return 'danger'
  if (value.includes('enable') || value.includes('create') || value === 'login') return 'success'
  if (value.includes('disable') || value.includes('stop') || value.includes('update')) {
    return 'warning'
  }
  return 'info'
}

const formatTime = (value: number): string => {
  if (!value) return '-'
  const date = new Date(value)
  const pad = (part: number) => String(part).padStart(2, '0')
  return `${date.getFullYear()}-${pad(date.getMonth() + 1)}-${pad(date.getDate())} ` +
    `${pad(date.getHours())}:${pad(date.getMinutes())}:${pad(date.getSeconds())}`
}

const formatObject = (row: AuditEvent): string => {
  if (row.objectType && row.objectId) return `${row.objectType}: ${row.objectId}`
  return row.objectId || row.objectType || '-'
}

const formatDetail = (detail?: Record<string, unknown>): string => {
  if (!detail || Object.keys(detail).length === 0) return ''
  try {
    return JSON.stringify(detail)
  } catch {
    return ''
  }
}

const fetchLogs = async (): Promise<void> => {
  loading.value = true
  try {
    const data = await getAuditLogs({
      operator: operator.value.trim() || undefined,
      action: action.value || undefined,
      startTime: startDate.value?.getTime(),
      endTime: endDate.value?.getTime(),
      page: page.value,
      pageSize: pageSize.value,
    })
    items.value = data.items || []
    total.value = data.total || 0
  } catch (error) {
    const message = error instanceof Error ? error.message : 'Failed to load audit logs'
    ElMessage.error(message)
  } finally {
    loading.value = false
  }
}

const handleSearch = (): void => {
  page.value = 1
  void fetchLogs()
}

const handleReset = (): void => {
  operator.value = ''
  action.value = ''
  startDate.value = null
  endDate.value = null
  page.value = 1
  void fetchLogs()
}

const handlePageChange = (nextPage: number): void => {
  page.value = nextPage
  void fetchLogs()
}

const handleSizeChange = (nextSize: number): void => {
  pageSize.value = nextSize
  page.value = 1
  void fetchLogs()
}

onMounted(() => {
  void fetchLogs()
})
</script>

<style scoped>
.audit-page {
  display: flex;
  flex-direction: column;
  gap: 20px;
  min-height: 100%;
}

.page-header {
  display: flex;
  align-items: flex-start;
  justify-content: space-between;
  gap: 16px;
}

.title-section {
  display: flex;
  flex-direction: column;
  gap: 8px;
}

.page-title {
  margin: 0;
  font-size: 28px;
  font-weight: 600;
  line-height: 1.2;
  color: var(--el-text-color-primary);
}

.page-subtitle {
  margin: 0;
  font-size: 14px;
  color: var(--el-text-color-secondary);
}

.filter-card,
.table-card {
  border-color: var(--el-border-color-light);
  background: var(--el-bg-color);
}

.filters {
  display: flex;
  align-items: center;
  flex-wrap: wrap;
  gap: 12px;
}

.filter-operator {
  width: 180px;
}

.filter-action {
  width: 190px;
}

.filter-date {
  width: 220px;
}

.date-separator {
  color: var(--el-text-color-secondary);
  font-size: 13px;
}

.audit-table {
  width: 100%;
}

.status-code {
  margin-left: 6px;
  color: var(--el-text-color-muted);
  font-size: 12px;
}

.detail-code {
  display: inline-block;
  max-width: 100%;
  white-space: pre-wrap;
  word-break: break-all;
  font-family: ui-monospace, SFMono-Regular, Menlo, Consolas, monospace;
  font-size: 12px;
  color: var(--el-text-color-secondary);
}

.pagination {
  display: flex;
  justify-content: flex-end;
  margin-top: 16px;
}

@media (max-width: 768px) {
  .page-header {
    flex-direction: column;
  }

  .filter-operator,
  .filter-action,
  .filter-date {
    width: 100%;
  }

  .date-separator {
    display: none;
  }

  .pagination {
    justify-content: center;
  }
}
</style>
