<script setup lang="ts">
import { computed, ref } from "vue";
import { useRoute, useRouter } from "vue-router";
import { NInput, NButton, NFormItem, NAlert, useMessage } from "naive-ui";
import { useSession } from "../session";
import { api } from "../api";
const route = useRoute(),
  router = useRouter(),
  session = useSession(),
  message = useMessage();
const init = computed(() => route.path === "/init"),
  username = ref(""),
  password = ref(""),
  confirm = ref(""),
  busy = ref(false),
  error = ref("");
async function submit() {
  if (busy.value) return;
  error.value = "";
  if (init.value && password.value !== confirm.value) {
    error.value = "两次输入的密码不一致";
    return;
  }
  busy.value = true;
  try {
    if (init.value) {
      await api("/auth/init", "POST", {
        username: username.value,
        password: password.value,
      });
      session.initialized = true;
      message.success("初始化完成，请登录");
      password.value = "";
      confirm.value = "";
      await router.replace("/login");
    } else {
      await session.login(username.value, password.value);
      password.value = "";
      await router.replace("/");
    }
  } catch (e) {
    error.value = (e as Error).message;
  } finally {
    busy.value = false;
  }
}
</script>
<template>
  <div class="auth-screen">
    <div class="auth-story">
      <div class="brand">
        <span class="brand-mark">N</span
        ><span>Nginx <small>WEB CONSOLE</small></span>
      </div>
      <div>
        <div class="eyebrow">A SMALL CONSOLE. FULL CONTROL.</div>
        <h1>让站点管理，<br />回归简单。</h1>
        <p>跳转配置、静态部署、服务管理。<br />在一个工作空间里完成。</p>
        <div class="auth-capabilities">
          <span>302 跳转</span><span>静态站点</span><span>操作追踪</span>
        </div>
      </div>
      <small>NGINX WEB UI</small>
    </div>
    <section class="auth-form">
      <div class="eyebrow">{{ init ? "WELCOME ABOARD" : "WELCOME BACK" }}</div>
      <h2>{{ init ? "初始化控制台" : "登录工作空间" }}</h2>
      <p class="muted">
        {{
          init
            ? "创建第一个管理账户，开始管理你的站点。"
            : "使用你的管理账户继续。"
        }}
      </p>
      <n-alert v-if="error" type="error" class="mb">{{ error }}</n-alert>
      <form @submit.prevent="submit">
        <n-form-item label="用户名"
          ><n-input
            v-model:value="username"
            placeholder="3–64 位字母、数字或 _ . -"
            autocomplete="username"
            autofocus /></n-form-item
        ><n-form-item :label="init ? '密码（10–72 字节）' : '密码'"
          ><n-input
            v-model:value="password"
            type="password"
            :autocomplete="init ? 'new-password' : 'current-password'"
            show-password-on="click"
            placeholder="请输入密码" /></n-form-item
        ><n-form-item v-if="init" label="确认密码"
          ><n-input
            v-model:value="confirm"
            type="password"
            autocomplete="new-password"
            placeholder="再次输入密码" /></n-form-item
        ><n-button
          block
          size="large"
          type="primary"
          attr-type="submit"
          :loading="busy"
          >{{ init ? "创建初始账户" : "登录控制台" }} <app-icon name="lucide:arrow-right" class="inline-arrow" /></n-button
        >
      </form>
      <p class="auth-note">
        {{ init ? "系统初始化后将关闭此入口。" : "" }}
      </p>
    </section>
  </div>
</template>
