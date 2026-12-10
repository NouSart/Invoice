<script setup lang="ts">
import { Plus } from '@element-plus/icons-vue'
import { ElMessage } from 'element-plus'
import PageHeader from '@/components/PageHeader.vue'
import EmptyState from '@/components/EmptyState.vue'

/**
 * 后台 · 用户与权限。
 * TODO(B2-T1): 接 /api/admin/users（GET/POST）、/api/admin/users/{id}/status、
 * /api/admin/users/{id}/permissions；账号由系统生成 10 位随机数。
 * TODO(B2-T1): 新建默认 ac_cmt=1、ac_list=1，其余 0。
 */
function handleCreate(): void {
  ElMessage.warning('新建用户接口未接入（等待 B2-T1）')
}
</script>

<template>
  <div class="page">
    <PageHeader title="用户与权限" description="5 个开关逐人配置；停用后立即失效">
      <template #actions>
        <el-button type="primary" :icon="Plus" @click="handleCreate">新建用户</el-button>
      </template>
    </PageHeader>

    <el-card shadow="never">
      <EmptyState description="暂无用户" />
    </el-card>
  </div>
</template>
