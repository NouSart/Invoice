<script setup lang="ts">
import { computed, type Component } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import {
  Clock,
  Document,
  Download,
  Tickets,
  User,
} from '@element-plus/icons-vue'
import type { Permission } from '@/stores/auth'
import { useAuthStore } from '@/stores/auth'

const route = useRoute()
const router = useRouter()
const auth = useAuthStore()

const ICONS: Record<string, Component> = { Tickets, Clock, Download, User, Document }

function iconOf(name?: string): Component {
  return (name && ICONS[name]) || Tickets
}

interface MenuItem {
  path: string
  title: string
  icon?: string
  permission?: Permission[]
}

/**
 * 菜单从路由派生：`meta.title` 且非 `hidden`、非 `public` 的路由就是菜单项。
 * 路由是唯一来源，不再维护 navItems 副本（评审 R4）。
 */
const allMenuItems = computed<MenuItem[]>(() =>
  router
    .getRoutes()
    .filter((r) => Boolean(r.meta.title) && !r.meta.hidden && !r.meta.public)
    .map((r) => ({
      path: r.path,
      title: r.meta.title as string,
      icon: r.meta.icon,
      permission: r.meta.permission,
    }))
    .filter((item) => !item.permission || auth.canAny(item.permission)),
)

const menuItems = computed(() => allMenuItems.value.filter((i) => !i.path.startsWith('/admin')))
const adminMenuItems = computed(() => allMenuItems.value.filter((i) => i.path.startsWith('/admin')))
const showAdmin = computed(() => adminMenuItems.value.length > 0)

/** 详情/新建页复用所属列表页的高亮（routes meta.menuPath）。 */
const currentPath = computed(() => route.meta.menuPath ?? route.path)

async function handleLogout(): Promise<void> {
  await auth.logout()
  await router.replace({ name: 'login' })
}
</script>

<template>
  <el-container class="layout">
    <el-aside class="layout__aside" :width="'var(--layout-aside-width)'">
      <div class="brand">
        <span class="brand__mark">票</span>
        <span class="brand__text">发票报销管理</span>
      </div>

      <el-menu
        :default-active="currentPath"
        router
        class="layout__menu"
        background-color="transparent"
      >
        <el-menu-item v-for="item in menuItems" :key="item.path" :index="item.path">
          <el-icon><component :is="iconOf(item.icon)" /></el-icon>
          <span>{{ item.title }}</span>
        </el-menu-item>

        <el-sub-menu v-if="showAdmin" index="admin">
          <template #title>
            <el-icon><component :is="iconOf('Document')" /></el-icon>
            <span>后台</span>
          </template>
          <el-menu-item v-for="item in adminMenuItems" :key="item.path" :index="item.path">
            {{ item.title }}
          </el-menu-item>
        </el-sub-menu>
      </el-menu>
    </el-aside>

    <el-container>
      <el-header class="layout__header">
        <div class="layout__crumb">{{ route.meta.title ?? '' }}</div>
        <el-dropdown trigger="click">
          <span class="layout__user">
            {{ auth.user?.name ?? '未登录' }}
            <el-icon class="layout__caret"><Clock /></el-icon>
          </span>
          <template #dropdown>
            <el-dropdown-menu>
              <el-dropdown-item @click="handleLogout">退出登录</el-dropdown-item>
            </el-dropdown-menu>
          </template>
        </el-dropdown>
      </el-header>

      <el-main class="layout__main">
        <router-view />
      </el-main>
    </el-container>
  </el-container>
</template>

<style scoped>
.layout {
  height: 100%;
}

.layout__aside {
  background: var(--color-bg-card);
  border-right: 1px solid var(--color-border-light);
  display: flex;
  flex-direction: column;
}

.brand {
  height: var(--layout-header-height);
  display: flex;
  align-items: center;
  gap: var(--space-2);
  padding: 0 var(--space-4);
  border-bottom: 1px solid var(--color-border-light);
}

.brand__mark {
  width: var(--size-brand);
  height: var(--size-brand);
  border-radius: var(--radius-sm);
  background: var(--color-text-primary);
  color: var(--color-text-inverse);
  display: inline-flex;
  align-items: center;
  justify-content: center;
  font-size: var(--text-sm);
}

.brand__text {
  font-weight: 600;
  font-size: var(--text-base);
}

.layout__menu {
  border-right: none;
  flex: 1;
  overflow-y: auto;
}

.layout__header {
  height: var(--layout-header-height);
  display: flex;
  align-items: center;
  justify-content: space-between;
  background: var(--color-bg-card);
  border-bottom: 1px solid var(--color-border-light);
}

.layout__crumb {
  font-size: var(--text-base);
  color: var(--color-text-regular);
}

.layout__user {
  display: inline-flex;
  align-items: center;
  gap: var(--space-1);
  cursor: pointer;
  font-size: var(--text-sm);
  color: var(--color-text-regular);
}

.layout__caret {
  color: var(--color-text-placeholder);
}

.layout__main {
  padding: 0;
  background: var(--color-bg-page);
  overflow-y: auto;
}
</style>
