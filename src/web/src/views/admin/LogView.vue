<script setup lang="ts">
import { reactive } from 'vue'
import PageHeader from '@/components/PageHeader.vue'
import EmptyState from '@/components/EmptyState.vue'

/**
 * 后台 · 操作日志（cmt_log）。
 * TODO(B2-T3): 接 GET /api/admin/logs；按人/类型/时间筛选、分页。
 */
const filters = reactive({
  actor: '',
  cmtType: undefined as number | undefined,
  dateRange: [] as string[],
})

/** cmt_type 0–10（supplement-v1.4 §6）。 */
const typeOptions = [
  { value: 0, label: '创建' },
  { value: 1, label: '更新' },
  { value: 2, label: '撤回' },
  { value: 4, label: '确认' },
  { value: 7, label: '登录失败' },
  { value: 9, label: '启用/禁用' },
  { value: 10, label: '新建用户' },
]
</script>

<template>
  <div class="page">
    <PageHeader title="操作日志" description="创建/更新/撤回/提交/确认/导出/权限变更全部留痕" />

    <el-card shadow="never">
      <el-form :model="filters" inline class="filters">
        <el-form-item label="操作人">
          <el-input v-model="filters.actor" placeholder="用户 id" clearable />
        </el-form-item>
        <el-form-item label="类型">
          <el-select v-model="filters.cmtType" placeholder="全部" clearable style="width: 140px">
            <el-option
              v-for="option in typeOptions"
              :key="option.value"
              :label="option.label"
              :value="option.value"
            />
          </el-select>
        </el-form-item>
        <el-form-item label="时间">
          <el-date-picker
            v-model="filters.dateRange"
            type="daterange"
            value-format="YYYY-MM-DD"
            start-placeholder="开始"
            end-placeholder="结束"
          />
        </el-form-item>
        <el-form-item>
          <el-button type="primary">查询</el-button>
        </el-form-item>
      </el-form>

      <EmptyState description="暂无日志" />
    </el-card>
  </div>
</template>

<style scoped>
.filters {
  margin-bottom: var(--space-2);
}
</style>
