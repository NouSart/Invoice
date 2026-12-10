<script setup lang="ts">
import { reactive, ref } from 'vue'
import { useRouter } from 'vue-router'
import { Plus } from '@element-plus/icons-vue'
import PageHeader from '@/components/PageHeader.vue'
import EmptyState from '@/components/EmptyState.vue'
import { useAuthStore } from '@/stores/auth'

const router = useRouter()
const auth = useAuthStore()

/**
 * 四 Tab（supplement-v1.4 §5.5）：前三类不含待修订，待修订单列。
 * TODO(B6-T2): 计数与列表接 /api/records/counts、/api/records。
 */
const activeTab = ref<'unprocessed' | 'processed' | 'reimbursed' | 'pending_revision'>('unprocessed')

const counts = reactive({
  unprocessed: 0,
  processed: 0,
  reimbursed: 0,
  pending_revision: 0,
})

const tabs = [
  { name: 'unprocessed', label: '未处理' },
  { name: 'processed', label: '已处理' },
  { name: 'reimbursed', label: '已报销' },
  { name: 'pending_revision', label: '待修订' },
] as const

function goCreate(): void {
  void router.push({ name: 'record-create' })
}
</script>

<template>
  <div class="page">
    <PageHeader title="报销记录" description="一条记录对应一张发票，四类材料齐全后进入已处理">
      <template #actions>
        <el-button v-if="auth.can('ac_cmt')" type="primary" :icon="Plus" @click="goCreate">
          新建报销
        </el-button>
      </template>
    </PageHeader>

    <el-card shadow="never" class="records">
      <el-tabs v-model="activeTab">
        <el-tab-pane v-for="tab in tabs" :key="tab.name" :name="tab.name">
          <template #label>
            <span class="tab-label">
              {{ tab.label }}
              <el-tag v-if="counts[tab.name] > 0" size="small" round>{{ counts[tab.name] }}</el-tag>
            </span>
          </template>
          <EmptyState description="暂无记录">
            <!-- TODO(B3-T2): 列表接口就绪后替换为 el-table -->
          </EmptyState>
        </el-tab-pane>
      </el-tabs>
    </el-card>
  </div>
</template>

<style scoped>
.records :deep(.el-card__body) {
  padding: var(--space-2) var(--space-4) var(--space-4);
}

.tab-label {
  display: inline-flex;
  align-items: center;
  gap: var(--space-1);
}
</style>
