<script setup lang="ts">
import { computed } from 'vue'
import type { InvType } from '@/types/domain'

/**
 * F0 界面规范 · 状态标签：inv_type 0/1/2/3 的唯一渲染出口。
 * 任何页面不得自己写状态文案或颜色。
 *
 * 枚举值定义在 `types/domain.ts`，本组件只负责展示映射；
 * 不在 .vue 里导出类型（非标准写法，也不利于跨文件引用）。
 */
const props = defineProps<{ value: InvType }>()

const META: Record<InvType, { text: string; color: string }> = {
  0: { text: '未处理', color: 'var(--color-status-unprocessed)' },
  1: { text: '已处理', color: 'var(--color-status-processed)' },
  2: { text: '已报销', color: 'var(--color-status-reimbursed)' },
  3: { text: '待修订', color: 'var(--color-status-revision)' },
}

const meta = computed(() => META[props.value] ?? META[0])
</script>

<template>
  <span class="status-tag" :style="{ borderColor: meta.color, color: meta.color }">
    <i class="status-tag__dot" :style="{ background: meta.color }" />
    {{ meta.text }}
  </span>
</template>

<style scoped>
.status-tag {
  display: inline-flex;
  align-items: center;
  gap: var(--space-1);
  padding: 0 var(--space-2);
  height: var(--size-status-tag);
  border: 1px solid;
  border-radius: var(--radius-sm);
  font-size: var(--text-sm);
  line-height: 1;
  background: var(--color-bg-card);
}

.status-tag__dot {
  width: var(--size-status-dot);
  height: var(--size-status-dot);
  border-radius: 50%;
}
</style>
