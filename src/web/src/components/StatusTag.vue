<script setup lang="ts">
import { computed } from 'vue'

/**
 * F0 界面规范 · 状态标签：inv_type 0/1/2/3 的唯一渲染入口。
 *
 * TODO(C0-T1): 枚举改为引用生成的类型；当前字面量与 supplement-v1.4 §1 对齐：
 *   0 未处理 · 1 已处理 · 2 已报销 · 3 待修订
 * 任何页面不得自己写状态文案或颜色。
 */
export type InvType = 0 | 1 | 2 | 3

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
  height: 22px;
  border: 1px solid;
  border-radius: var(--radius-sm);
  font-size: var(--text-sm);
  line-height: 1;
  background: var(--color-bg-card);
}

.status-tag__dot {
  width: 6px;
  height: 6px;
  border-radius: 50%;
}
</style>
