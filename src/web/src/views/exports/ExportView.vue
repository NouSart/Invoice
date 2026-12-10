<script setup lang="ts">
import { ElMessage } from 'element-plus'
import PageHeader from '@/components/PageHeader.vue'
import EmptyState from '@/components/EmptyState.vue'

/**
 * 导出页：三类导出（未处理/已处理/已报销），待修订不参与导出。
 * TODO(B7-T1/T2): 接 POST /api/exports、GET /api/exports/{id}；同类别 pending/running 返回 409。
 */
const categories = [
  { value: 0, label: '未处理', description: '材料未齐的记录' },
  { value: 1, label: '已处理', description: '材料齐全、待确认' },
  { value: 2, label: '已报销', description: '已完成最终确认' },
]

function handleExport(_category: number): void {
  ElMessage.warning('导出接口未接入（等待 B7-T1）')
}
</script>

<template>
  <div class="page">
    <PageHeader title="导出" description="按状态打包 ZIP；待修订不参与导出" />

    <div class="categories">
      <el-card v-for="item in categories" :key="item.value" shadow="never" class="category">
        <div class="category__title">{{ item.label }}</div>
        <div class="category__desc">{{ item.description }}</div>
        <el-button type="primary" plain @click="handleExport(item.value)">导出 ZIP</el-button>
      </el-card>
    </div>

    <el-card shadow="never" class="tasks">
      <template #header>导出任务</template>
      <EmptyState description="暂无导出任务" />
    </el-card>
  </div>
</template>

<style scoped>
.categories {
  display: grid;
  grid-template-columns: repeat(3, minmax(0, 1fr));
  gap: var(--space-3);
  margin-bottom: var(--space-4);
}

.category__title {
  font-weight: 600;
  margin-bottom: var(--space-1);
}

.category__desc {
  color: var(--color-text-secondary);
  font-size: var(--text-sm);
  margin-bottom: var(--space-3);
}

.tasks :deep(.el-card__body) {
  padding: 0 var(--space-4) var(--space-4);
}
</style>
