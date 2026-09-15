<script setup lang="ts">
import { computed, ref, h } from "vue";
import { useRoute, useRouter } from "vue-router";
import {
  NButton,
  NModal,
  NInput,
  NFormItem,
  NDropdown,
  useMessage,
} from "naive-ui";
import { useSession } from "../session";
import AppIcon from "./AppIcon.vue";
import { api } from "../api";
const route = useRoute(),
  router = useRouter(),
  session = useSession(),
  message = useMessage();
const authPage = computed(() => ["/init", "/login"].includes(route.path));
const menu = [
  { to: "/", label: "Dashboard", icon: "lucide:layout-dashboard" },
  { to: "/sites", label: "站点管理", icon: "lucide:globe" },
  { to: "/nginx", label: "Nginx 管理", icon: "lucide:server" },
  { to: "/users", label: "用户管理", icon: "lucide:users" },
  { to: "/audit", label: "操作日志", icon: "lucide:scroll-text" },
];
const passwordOpen = ref(false),
  oldPassword = ref(""),
  password = ref(""),
  busy = ref(false);
async function account(key: string) {
  if (key === "password") {
    oldPassword.value = "";
    password.value = "";
    passwordOpen.value = true;
    return;
  }
  try {
    await session.logout();
    await router.push("/login");
  } catch (e) {
    message.error((e as Error).message);
  }
}
async function changePassword() {
  if (busy.value) return;
  busy.value = true;
  try {
    await api("/account/password", "PUT", {
      old_password: oldPassword.value,
      password: password.value,
    });
    passwordOpen.value = false;
    session.user = null;
    message.success("密码已修改，请重新登录");
    await router.push("/login");
  } catch (e) {
    message.error((e as Error).message);
  } finally {
    busy.value = false;
  }
}
</script>
<template>
  <router-view v-if="authPage" />
  <div v-else class="workspace">
    <aside class="sidebar">
      <router-link class="brand" to="/"
        ><span class="brand-mark">N</span
        ><span>Nginx <small>WEB CONSOLE</small></span></router-link
      >
      <div class="nav-caption">工作空间</div>
      <nav>
        <router-link
          v-for="item in menu"
          :key="item.to"
          :to="item.to"
          :class="{ active: route.path === item.to }"
          ><app-icon class="nav-icon" :name="item.icon" :size="20" />{{ item.label }}</router-link
        >
      </nav>
      <div class="sidebar-foot">
        <span class="status-dot"></span>
        <small>投放链接控制台</small>
      </div>
    </aside>
    <div class="main">
      <header class="topbar">
        <span
          >Nginx / <strong>{{ route.meta.title }}</strong></span
        ><n-dropdown
          :options="[
            { label: '修改我的密码', key: 'password', icon: () => h(AppIcon, { name: 'lucide:key-round' }) },
            { label: '退出登录', key: 'logout', icon: () => h(AppIcon, { name: 'lucide:log-out' }) },
          ]"
          @select="account"
          ><n-button quaternary
            ><span class="avatar">{{
              (session.user?.username || "U").slice(0, 1).toUpperCase()
            }}</span
            >{{ session.user?.username || "管理账户" }}<app-icon name="lucide:chevron-down" :size="16" class="account-chevron" /></n-button
          ></n-dropdown
        >
      </header>
      <main class="content">
        <div class="page-heading">
          <div>
            <div class="eyebrow">NGINX WEB UI</div>
            <h1>{{ route.meta.title }}</h1>
            <p>{{ route.meta.subtitle }}</p>
          </div>
        </div>
        <router-view />
      </main>
    </div>
  </div>
  <n-modal
    v-model:show="passwordOpen"
    preset="card"
    title="修改我的密码"
    class="form-modal !mt-30"
    ><form @submit.prevent="changePassword">
      <n-form-item label="原密码"
        ><n-input
          v-model:value="oldPassword"
          type="password"
          autocomplete="current-password"
          show-password-on="click" /></n-form-item
      ><n-form-item label="新密码（10–72 字节）"
        ><n-input
          v-model:value="password"
          type="password"
          autocomplete="new-password"
          show-password-on="click"
      /></n-form-item>
      <p class="muted">修改后，你的所有会话都将失效。</p>
      <div class="form-actions">
        <n-button @click="passwordOpen = false">取消</n-button
        ><n-button type="primary" attr-type="submit" :loading="busy"
          >确认修改</n-button
        >
      </div>
    </form></n-modal
  >
</template>
