<script setup lang="ts">
/** F0 界面规范 · 页面标题栏：标题 + 右侧操作区。所有页面必须用它，禁止各页自拼。 */
defineProps<{
  title: string
  description?: string
}>()
</script>

<template>
  <header class="page__header">
    <div class="page__heading">
      <h1 class="page__title">{{ title }}</h1>
      <p v-if="description" class="page__desc">{{ description }}</p>
    </div>
    <div class="page__actions">
      <slot name="actions" />
    </div>
  </header>
</template>

<style scoped>
.page__heading {
  display: flex;
  flex-direction: column;
  gap: var(--space-1);
}

.page__desc {
  margin: 0;
  font-size: var(--text-sm);
  color: var(--color-text-secondary);
}
</style>
