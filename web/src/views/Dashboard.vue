<script setup lang="ts">
import { ref, onMounted, computed } from "vue";
import { NButton, NTag, NAlert, NSkeleton } from "naive-ui";
import { api } from "../api";
import type { Site, NginxStatus, AuditPage, Audit } from "../types";
import { dateTime } from "../types";
import AuditTable from "../components/AuditTable.vue";
import VersionCard from "../components/VersionCard.vue";
const sites = ref<Site[]>([]),
  nginx = ref<NginxStatus | null>(null),
  logs = ref<Audit[]>([]),
  error = ref(""),
  loading = ref(true);
const enabled = computed(() => sites.value.filter((s) => s.enabled).length),
  statics = computed(
    () => sites.value.filter((s) => s.type === "static").length,
  );
async function load() {
  loading.value = true;
  error.value = "";
  try {
    const [s, n, a] = await Promise.all([
      api<Site[]>("/sites"),
      api<NginxStatus>("/nginx/status"),
      api<AuditPage>("/audit-logs?page_size=6"),
    ]);
    sites.value = s;
    nginx.value = n;
    logs.value = a.items;
  } catch (e) {
    error.value = (e as Error).message;
  } finally {
    loading.value = false;
  }
}
onMounted(load);
</script>
<template>
  <VersionCard />
  <n-alert v-if="error" type="error" class="mb"
    >{{ error }} <n-button text @click="load">重试</n-button></n-alert
  ><template v-if="loading"
    ><n-skeleton height="120px" /><n-skeleton
      height="280px"
      class="mt" /></template
  ><template v-else
    ><div class="stats-grid">
      <section class="stat-card">
        <span>全部站点</span
        ><strong>{{ sites.length }}<small>个</small></strong>
        <p>控制台管理的站点</p>
      </section>
      <section class="stat-card">
        <span>已启用</span><strong>{{ enabled }}<small>个</small></strong>
        <p><i class="status-dot"></i> 配置处于启用状态</p>
      </section>
      <section class="stat-card">
        <span>302 跳转</span
        ><strong>{{ sites.length - statics }}<small>个</small></strong>
        <p>精确跳转至目标 URL</p>
      </section>
      <section class="stat-card">
        <span>静态站点</span><strong>{{ statics }}<small>个</small></strong>
        <p>通过 ZIP 部署的网站</p>
      </section>
    </div>
    <div class="dashboard-middle">
      <section class="panel">
        <div class="panel-heading">
          <h2>Nginx 配置状态</h2>
          <n-tag
            :type="
              nginx?.last_test && !nginx.last_test.skipped
                ? nginx.last_test.exit_code === 0
                  ? 'success'
                  : 'error'
                : 'default'
            "
            :bordered="false"
            >{{
              nginx?.local_mode
                ? "本地模拟"
                : !nginx?.last_test
                ? "尚未检测"
                : nginx.last_test.exit_code === 0
                  ? "检测通过"
                  : "检测失败"
            }}</n-tag
          >
        </div>
        <dl class="detail-list">
          <div>
            <dt>配置目录</dt>
            <dd class="mono">{{ nginx?.config_dir }}</dd>
          </div>
          <div>
            <dt>配置文件</dt>
            <dd>{{ nginx?.config_count }} 个</dd>
          </div>
          <div>
            <dt>应用方式</dt>
            <dd>
              {{
                nginx?.local_mode
                  ? "本地模拟，不执行 Nginx"
                  : nginx?.auto_reload
                  ? "保存后自动检测并 Reload"
                  : "手动检测与 Reload"
              }}
            </dd>
          </div>
          <div>
            <dt>最近检测</dt>
            <dd>
              {{
                nginx?.last_test ? dateTime(nginx.last_test.at) : "暂无检测记录"
              }}
            </dd>
          </div>
        </dl>
        <router-link to="/nginx"
          ><n-button>前往 Nginx 管理 <app-icon name="lucide:arrow-right" class="inline-arrow" /></n-button></router-link
        >
      </section>
      <section class="quick-panel">
        <span class="eyebrow">QUICK START</span>
        <h2>下一个站点，<br />从这里开始。</h2>
        <p>创建跳转或静态站点，<br />集中管理你的域名与内容。</p>
        <router-link to="/sites"
          ><n-button color="#ffffff" text-color="#125445"
            >管理站点 <app-icon name="lucide:arrow-right" class="inline-arrow" /></n-button
          ></router-link
        >
      </section>
    </div>
    <section class="panel no-padding">
      <div class="panel-heading padded">
        <h2>最近操作</h2>
        <router-link to="/audit">查看全部 <app-icon name="lucide:arrow-right" class="inline-arrow" /></router-link>
      </div>
      <AuditTable :items="logs" /></section
  ></template>
</template>
