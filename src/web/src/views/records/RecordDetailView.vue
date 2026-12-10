<script setup lang="ts">
import { useRoute } from 'vue-router'
import PageHeader from '@/components/PageHeader.vue'
import StatusTag from '@/components/StatusTag.vue'
import type { InvType } from '@/types/domain'

const route = useRoute()

/** TODO(B3-T2): 接 GET /api/records/{id}；当前仅占位。 */
const invType: InvType = 0

/** 四类材料（README §5）；实物类要求"使用记录"，非实物类不要求。 */
const materials = [
  { key: 'invoice', label: '发票', required: true },
  { key: 'verify', label: '查验结果', required: true },
  { key: 'payment', label: '支付记录', required: true },
  { key: 'usage', label: '使用记录', required: false },
] as const
</script>

<template>
  <div class="page">
    <PageHeader :title="`报销详情 · ${route.params.id ?? ''}`">
      <template #actions>
        <StatusTag :value="invType" />
      </template>
    </PageHeader>

    <el-card shadow="never" class="section">
      <template #header>基本信息</template>
      <el-descriptions :column="2" border>
        <el-descriptions-item label="发票号码">{{ route.params.id }}</el-descriptions-item>
        <el-descriptions-item label="状态"><StatusTag :value="invType" /></el-descriptions-item>
        <el-descriptions-item label="金额">—</el-descriptions-item>
        <el-descriptions-item label="开票日期">—</el-descriptions-item>
        <el-descriptions-item label="销售方">—</el-descriptions-item>
        <el-descriptions-item label="购买方">—</el-descriptions-item>
      </el-descriptions>
    </el-card>

    <el-card shadow="never" class="section">
      <template #header>材料</template>
      <div class="materials">
        <div v-for="item in materials" :key="item.key" class="material">
          <div class="material__head">
            <span class="material__name">{{ item.label }}</span>
            <el-tag v-if="item.required" size="small" type="info">必需</el-tag>
            <el-tag v-else size="small">选填</el-tag>
          </div>
          <!-- TODO(B5-T2/T3): 上传/下载/删除接入 MaterialService -->
          <div class="material__body">暂无文件</div>
        </div>
      </div>
    </el-card>
  </div>
</template>

<style scoped>
.section + .section {
  margin-top: var(--space-4);
}

.materials {
  display: grid;
  grid-template-columns: repeat(2, minmax(0, 1fr));
  gap: var(--space-3);
}

.material {
  border: 1px dashed var(--color-border);
  border-radius: var(--radius-md);
  padding: var(--space-3);
}

.material__head {
  display: flex;
  align-items: center;
  gap: var(--space-2);
  margin-bottom: var(--space-2);
}

.material__name {
  font-weight: 600;
}

.material__body {
  color: var(--color-text-secondary);
  font-size: var(--text-sm);
}
</style>
