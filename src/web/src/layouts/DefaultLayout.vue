<script setup lang="ts">
import { computed } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import {
  Clock,
  Document,
  Download,
  Tickets,
  User,
} from '@element-plus/icons-vue'
import { adminItems, navItems } from '@/router'
import { useAuthStore } from '@/stores/auth'

const route = useRoute()
const router = useRouter()
const auth = useAuthStore()

const ICONS = { Tickets, Clock, Download, User, Document } as const

type NavItem = (typeof navItems)[number] | (typeof adminItems)[number]

function visible(item: NavItem): boolean {
  const required = (item as { permission?: readonly string[] }).permission
  return !required || auth.canAny(required as never)
}

const menuItems = computed(() => navItems.filter(visible))
const adminMenuItems = computed(() => adminItems.filter(visible))
const showAdmin = computed(() => adminMenuItems.value.length > 0)

const currentPath = computed(() => route.path)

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
          <el-icon><component :is="ICONS[item.icon as keyof typeof ICONS]" /></el-icon>
          <span>{{ item.title }}</span>
        </el-menu-item>

        <el-sub-menu v-if="showAdmin" index="admin">
          <template #title>
            <el-icon><component :is="ICONS.Document" /></el-icon>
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
  width: 24px;
  height: 24px;
  border-radius: var(--radius-sm);
  background: var(--color-text-primary);
  color: #fff;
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
