<script setup lang="ts">
import { reactive } from 'vue'
import PageHeader from '@/components/PageHeader.vue'
import EmptyState from '@/components/EmptyState.vue'

/**
 * 历史页：筛选 + 分页。
 * TODO(B6-T2): 接 GET /api/records；可见范围以权限为准（ac_check/ac_set 全部，
 * ac_list/ac_cmt 仅自己，皆无 403）；计数与列表同口径。
 */
const filters = reactive({
  status: undefined as number | undefined,
  keyword: '',
  dateRange: [] as string[],
})

const statusOptions = [
  { value: 0, label: '未处理' },
  { value: 1, label: '已处理' },
  { value: 2, label: '已报销' },
  { value: 3, label: '待修订' },
]
</script>

<template>
  <div class="page">
    <PageHeader title="历史记录" description="按状态、日期、关键词筛选">

    </PageHeader>

    <el-card shadow="never">
      <el-form :model="filters" inline class="filters">
        <el-form-item label="状态">
          <el-select v-model="filters.status" placeholder="全部" clearable style="width: 140px">
            <el-option
              v-for="option in statusOptions"
              :key="option.value"
              :label="option.label"
              :value="option.value"
            />
          </el-select>
        </el-form-item>
        <el-form-item label="开票日期">
          <el-date-picker
            v-model="filters.dateRange"
            type="daterange"
            value-format="YYYY-MM-DD"
            start-placeholder="开始"
            end-placeholder="结束"
          />
        </el-form-item>
        <el-form-item label="关键词">
          <el-input v-model="filters.keyword" placeholder="发票号码 / 销售方" clearable />
        </el-form-item>
        <el-form-item>
          <el-button type="primary">查询</el-button>
          <el-button>重置</el-button>
        </el-form-item>
      </el-form>

      <EmptyState description="暂无历史记录" />
    </el-card>
  </div>
</template>

<style scoped>
.filters {
  margin-bottom: var(--space-2);
}
</style>
