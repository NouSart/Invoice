<script setup lang="ts">
/**
 * F0 界面规范 · 空态：所有列表/详情在"无数据"时必须用它。
 * 三态（空/加载/错误）统一：空态用本组件，加载用 el-skeleton，错误用本组件 + 重试插槽。
 */
withDefaults(
  defineProps<{
    description?: string
    /** 空态高度，默认撑满内容区 */
    minHeight?: string
  }>(),
  {
    description: '暂无数据',
    minHeight: 'var(--size-empty-min)',
  },
)
</script>

<template>
  <div class="empty" :style="{ minHeight }">
    <el-empty :description="description">
      <slot />
    </el-empty>
  </div>
</template>

<style scoped>
.empty {
  display: flex;
  align-items: center;
  justify-content: center;
}
</style>
