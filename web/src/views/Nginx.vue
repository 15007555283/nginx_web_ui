<script setup lang="ts">
import { ref, onMounted } from "vue";
import { NButton, NTag, NAlert, useDialog, useMessage } from "naive-ui";
import { api, APIError } from "../api";
import type { Command, NginxStatus } from "../types";
import { dateTime } from "../types";
const status = ref<NginxStatus | null>(null),
  result = ref<Command | null>(null),
  busy = ref(""),
  error = ref(""),
  dialog = useDialog(),
  message = useMessage();
async function load() {
  try {
    status.value = await api<NginxStatus>("/nginx/status");
    error.value = "";
  } catch (e) {
    error.value = (e as Error).message;
  }
}
async function run(action: string) {
  if (busy.value) return false;
  busy.value = action;
  try {
    result.value = await api<Command>("/nginx/" + action, "POST");
    message.success(result.value.skipped ? "本地模式：已跳过 Nginx 命令" : "命令执行成功");
  } catch (e) {
    if (e instanceof APIError && e.data) result.value = e.data as Command;
    message.error((e as Error).message);
    return false;
  } finally {
    busy.value = "";
    await load();
  }
}
function confirm(action: string) {
  const d = dialog.warning({
    class: "!mt-30",
    maskClosable: false,
    closeOnEsc: false,
    onClose: () => !d.loading,
    onNegativeClick: () => !d.loading,
    title: action === "reload" ? "Reload Nginx" : "Restart Nginx",
    content:
      action === "reload"
        ? "确认检测并重新加载 Nginx 配置？"
        : "确认检测并重启 Nginx？重启可能短暂中断所有站点服务。",
    positiveText: "确认执行",
    negativeText: "取消",
    onPositiveClick: async () => {
      if (d.loading) return false;
      d.loading = true;
      try { return await run(action); }
      finally { d.loading = false; }
    },
  });
}
onMounted(load);
</script>
<template>
  <n-alert v-if="status?.local_mode" type="info" class="mb">本地模式：站点数据和配置预览保存在 data/local，Nginx 检测、Reload、Restart 均不执行。Cloudflare 仍由配置中的 enabled 独立控制。</n-alert>
  <n-alert v-if="error" type="error" class="mb"
    >{{ error }} <n-button text @click="load">重试</n-button></n-alert
  >
  <section class="panel">
    <div class="panel-heading">
      <h2>服务配置</h2>
      <n-tag
        :bordered="false"
        :type="status?.auto_reload ? 'success' : 'warning'"
        >{{ status?.auto_reload ? "自动应用" : "手动应用" }}</n-tag
      >
    </div>
    <dl class="detail-list">
      <div>
        <dt>管理目录</dt>
        <dd class="mono">{{ status?.config_dir || "—" }}</dd>
      </div>
      <div>
        <dt>.conf 文件数量</dt>
        <dd>{{ status?.config_count ?? "—" }}</dd>
      </div>
      <div>
        <dt>最近检测</dt>
        <dd>
          {{
            status?.last_test
              ? `${dateTime(status.last_test.at)} · ${status.last_test.skipped ? "已跳过（本地模式）" : status.last_test.exit_code === 0 ? "通过" : "失败"}`
              : "尚未检测"
          }}
        </dd>
      </div>
    </dl>
    <n-alert type="info" :show-icon="false" class="mb">{{
      status?.auto_reload
        ? "站点配置保存后自动检测并 Reload；执行失败将尝试恢复旧配置。"
        : "站点配置只保存到磁盘。请检测配置，再手动 Reload 使其生效。"
    }}</n-alert>
    <div class="button-row">
      <n-button
        type="primary"
        :loading="busy === 'test'"
        :disabled="!!busy"
        @click="run('test')"
        ><template #icon><app-icon name="lucide:check" /></template>检测配置</n-button
      ><n-button
        :loading="busy === 'reload'"
        :disabled="!!busy"
        @click="confirm('reload')"
        ><template #icon><app-icon name="lucide:refresh-cw" /></template>Reload</n-button
      ><n-button
        type="error"
        secondary
        :loading="busy === 'restart'"
        :disabled="!!busy"
        @click="confirm('restart')"
        ><template #icon><app-icon name="lucide:power" /></template>Restart</n-button
      >
    </div>
  </section>
  <section class="panel mt">
    <div class="panel-heading">
      <h2>命令执行结果</h2>
      <n-tag
        v-if="result"
        :type="result.exit_code === 0 ? 'success' : 'error'"
        :bordered="false"
        >{{ result.skipped ? "已跳过（本地模式）" : `Exit ${result.exit_code}` }} · {{ result.duration_ms }} ms</n-tag
      >
    </div>
    <div class="terminal">
      <template v-if="result"
        ><div class="terminal-command">$ {{ result.command }}</div>
        <pre>{{ result.stdout || "(无标准输出)" }}</pre>
        <pre
          v-if="result.stderr"
          :class="{ 'terminal-error': result.exit_code !== 0 }"
          >{{ result.stderr }}</pre
        >
      </template>
      <p v-else>执行一次检测以查看结果。</p>
    </div>
    <p class="muted">
      检测结果反映配置检查情况，不代表服务进程的实时运行状态。
    </p>
  </section>
</template>
