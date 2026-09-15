<script setup lang="ts">
import { onMounted, ref } from "vue";
import { NAlert, NButton, NTag } from "naive-ui";
import { api } from "../api";
const version = ref("");
const latest = ref<{ latest: string; available: boolean; url: string } | null>(null);
const busy = ref(false);
const error = ref("");
async function load() {
  try {
    version.value = (await api<{ version: string }>("/system/version")).version;
  } catch (e) { error.value = (e as Error).message; }
}
async function check() {
  if (busy.value) return;
  busy.value = true;
  error.value = "";
  latest.value = null;
  try {
    const result = await api<{ current: string; latest: string; available: boolean; url: string }>("/system/check-update");
    version.value = result.current;
    latest.value = result;
  } catch (e) { error.value = (e as Error).message; }
  finally { busy.value = false; }
}
onMounted(load);
</script>
<template>
  <section class="panel mb">
    <div class="panel-heading">
      <h2>程序版本 <n-tag size="small" :bordered="false">{{ version || "—" }}</n-tag></h2>
      <n-button :loading="busy" @click="check">检查更新</n-button>
    </div>
    <n-alert v-if="error" type="error">{{ error }}</n-alert>
    <template v-if="latest">
      <p>
        {{ latest.available ? `发现新版本 ${latest.latest}` : `已是最新版本 ${latest.latest}` }}
        · <a :href="latest.url" target="_blank" rel="noopener noreferrer">查看 Release</a>
      </p>
      <p v-if="latest.available" class="muted">在服务器程序目录执行 <code>sudo ./nginx_web_ui update</code>，更新后重新登录。</p>
    </template>
  </section>
</template>
