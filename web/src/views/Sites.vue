<script setup lang="ts">
import { ref, reactive, computed, onMounted } from "vue";
import {
  NButton,
  NInput,
  NSelect,
  NTag,
  NEmpty,
  NModal,
  NFormItem,
  NSwitch,
  NAlert,
  NSpin,
  useDialog,
  useMessage,
} from "naive-ui";
import { api, APIError } from "../api";
import { useSession } from "../session";
import type { Site, SiteInput } from "../types";
import { dateTime } from "../types";
const session = useSession();
const rows = ref<Site[]>([]),
  loading = ref(false),
  busy = ref(false),
  error = ref(""),
  search = ref(""),
  filter = ref("all"),
  show = ref(false),
  editing = ref<Site | null>(null),
  dialog = useDialog(),
  message = useMessage();
const initial = (): SiteInput => ({
  name: "",
  primary_domain: "",
  type: "redirect",
  redirect_url: "",
  ssl: true,
});
const form = reactive<SiteInput>(initial()),
  filtered = computed(() =>
    rows.value.filter(
      (s) =>
        (filter.value === "all" || s.type === filter.value) &&
        [s.name, s.primary_domain]
          .join(" ")
          .toLowerCase()
          .includes(search.value.toLowerCase()),
    ),
  );
const uploadSite = ref<Site | null>(null),
  file = ref<File | null>(null),
  uploadOpen = ref(false);
async function load() {
  loading.value = true;
  error.value = "";
  try {
    rows.value = (await api<Site[]>("/sites")).sort(
      (a, b) => Date.parse(b.created_at) - Date.parse(a.created_at),
    );
  } catch (e) {
    error.value = (e as Error).message;
  } finally {
    loading.value = false;
  }
}
function edit(s: Site | null) {
  editing.value = s;
  Object.assign(
    form,
    s
      ? {
          name: s.name,
          primary_domain: s.primary_domain,
          type: s.type,
          redirect_url: s.redirect_url,
          ssl: s.ssl ?? false,
        }
      : initial(),
  );
  show.value = true;
}
async function save() {
  if (busy.value) return false;
  busy.value = true;
  try {
    const body = {
      ...form,
      // 新建时由服务端按 Cloudflare 配置决定是否启用灵活模式。
      ssl: !editing.value && form.ssl ? undefined : form.ssl,
    };
    await api(
      editing.value ? "/sites/" + editing.value.id : "/sites",
      editing.value ? "PUT" : "POST",
      body,
    );
    show.value = false;
    message.success("站点已保存");
    await load();
  } catch (e) {
    if (e instanceof APIError && e.status === 502 && e.data && typeof e.data === "object" && "id" in e.data) {
      editing.value = e.data as Site;
      await load();
    }
    message.error((e as Error).message);
    return false;
  } finally {
    busy.value = false;
  }
}
function confirmSave() {
  const d = dialog.warning({
    class: "!mt-30",
    maskClosable: false,
    closeOnEsc: false,
    onClose: () => !d.loading,
    onNegativeClick: () => !d.loading,
    title: "确认保存站点",
    content:
      editing.value?.type === "static" && form.type === "redirect"
        ? "静态站点改为跳转后将删除全部静态文件，确认保存？"
        : "保存将修改 Nginx 配置；自动应用模式下会检测并 Reload。",
    positiveText: "保存",
    negativeText: "取消",
    onPositiveClick: async () => {
      if (d.loading) return false;
      d.loading = true;
      try { return await save(); }
      finally { d.loading = false; }
    },
  });
}
function confirmDelete(title: string, content: string, action: () => Promise<void>) {
  const d = dialog.error({
    class: "!mt-30",
    maskClosable: false,
    closeOnEsc: false,
    onClose: () => !d.loading,
    onNegativeClick: () => !d.loading,
    title,
    content,
    positiveText: title,
    negativeText: "取消",
    onPositiveClick: async () => {
      if (d.loading) return false;
      d.loading = true;
      try {
        await action();
      } catch (e) {
        message.error((e as Error).message);
        return false;
      } finally { d.loading = false; }
    },
  });
}
function removeSite(s: Site) {
  const files = s.type === "static" ? "和静态文件" : "";
  const dnsHint = session.cloudflareEnabled
    ? "Cloudflare 解析会保留。如需清理解析，请先取消并选择“删除解析”。"
    : "";
  confirmDelete(
    "删除站点",
    `永久删除 ${s.primary_domain} 的本地站点配置${files}？${dnsHint}`,
    async () => {
      await api("/sites/" + s.id, "DELETE");
      message.success("站点已删除");
      await load();
    },
  );
}
function removeDNS(s: Site) {
  confirmDelete(
    "删除 Cloudflare 解析",
    `删除 ${s.primary_domain} 指向本源站的 DNS 记录？本地站点会保留，再次保存站点时会重新同步解析。`,
    async () => {
      await api("/sites/" + s.id + "/cloudflare-dns", "DELETE");
      message.success("Cloudflare 解析已清理");
    },
  );
}
function choose(s: Site) {
  uploadSite.value = s;
  file.value = null;
  uploadOpen.value = true;
}
function selectFile(e: Event) {
  file.value = (e.target as HTMLInputElement).files?.[0] || null;
}
function upload() {
  if (!file.value || !uploadSite.value) return;
  const selected = file.value,
    site = uploadSite.value;
  const d = dialog.warning({
    class: "!mt-30",
    maskClosable: false,
    closeOnEsc: false,
    onClose: () => !d.loading,
    onNegativeClick: () => !d.loading,
    title: "确认全量覆盖",
    content: `${site.primary_domain} 的现有文件将全部替换为 ${selected.name} 的内容。`,
    positiveText: "上传并替换",
    negativeText: "取消",
    onPositiveClick: async () => {
      if (d.loading || busy.value) return false;
      d.loading = true;
      busy.value = true;
      try {
        const data = new FormData();
        data.append("file", selected);
        await api("/sites/" + site.id + "/upload", "POST", data);
        uploadOpen.value = false;
        message.success("部署完成，全部文件已替换");
      } catch (e) {
        message.error((e as Error).message);
        return false;
      } finally {
        d.loading = false;
        busy.value = false;
      }
    },
  });
}
const syncing = ref(false);
const syncResult = ref<{ imported: number; skipped: { file: string; reason: string }[] } | null>(null);
async function syncSites() {
  if (syncing.value) return;
  syncing.value = true;
  try {
    syncResult.value = await api("/sites/sync", "POST");
    message.success(`同步完成，新增 ${syncResult.value!.imported} 个站点`);
    await load();
  } catch (e) { message.error((e as Error).message); }
  finally { syncing.value = false; }
}
onMounted(load);
</script>
<template>
  <n-alert v-if="error" type="error" class="mb"
    >{{ error }} <n-button text @click="load">重试</n-button></n-alert
  >
  <n-alert type="info" class="mb">同步站点会从 Nginx 配置导入支持的站点，已有记录保留。支持标准 302 跳转和静态站点。</n-alert>
  <n-alert v-if="syncResult" type="info" class="mb" closable @close="syncResult = null">
    同步完成：新增 {{ syncResult.imported }} 个，跳过 {{ syncResult.skipped.length }} 个。
    <ul v-if="syncResult.skipped.length">
      <li v-for="item in syncResult.skipped" :key="item.file">{{ item.file }}：{{ item.reason }}</li>
    </ul>
  </n-alert>
  <section class="panel no-padding">
    <div class="toolbar">
      <div class="filters">
        <n-input
          v-model:value="search"
          clearable
          placeholder="搜索名称或域名"
          aria-label="搜索站点"
        /><n-select
          v-model:value="filter"
          :options="[
            { label: '全部类型', value: 'all' },
            { label: '302 跳转', value: 'redirect' },
            { label: '静态站点', value: 'static' },
          ]"
          aria-label="站点类型"
        />
      </div>
      <div class="button-row">
        <n-button :loading="syncing" @click="syncSites"><template #icon><app-icon name="lucide:refresh-cw" /></template>同步站点</n-button>
        <n-button type="primary" @click="edit(null)"><template #icon><app-icon name="lucide:plus" /></template>创建站点</n-button>
      </div>
    </div>
    <n-spin :show="loading"
      ><div v-if="filtered.length" class="table-scroll">
        <table>
          <thead>
            <tr>
              <th>站点 / 域名</th>
              <th>类型</th>
              <th>状态</th>
              <th>目标 / 更新时间</th>
              <th class="right">操作</th>
            </tr>
          </thead>
          <tbody>
            <tr v-for="s in filtered" :key="s.id">
              <td>
                <strong>{{ s.name }}</strong>
                <div class="domain">{{ s.primary_domain }}</div>
              </td>
              <td>
                <n-tag
                  size="small"
                  :bordered="false"
                  :type="s.type === 'static' ? 'info' : 'default'"
                  >{{ s.type === "static" ? "静态站点" : "302 跳转" }}</n-tag
                >
              </td>
              <td>
                <n-tag
                  size="small"
                  :bordered="false"
                  :type="s.enabled ? 'success' : 'default'"
                  >{{ s.enabled ? "已启用" : "已禁用" }}</n-tag
                >
              </td>
              <td class="target-cell">
                <span v-if="s.type === 'redirect'">{{ s.redirect_url }}</span
                ><span v-else class="muted">ZIP 全量部署</span
                ><small class="cell-note">{{ dateTime(s.updated_at) }}</small>
              </td>
              <td>
                <div class="row-actions">
                  <n-button size="small" quaternary @click="edit(s)"
                    ><template #icon><app-icon name="lucide:pencil" /></template>编辑</n-button
                  ><n-button
                    v-if="s.type === 'static'"
                    size="small"
                    quaternary
                    type="primary"
                    @click="choose(s)"
                    ><template #icon><app-icon name="lucide:upload" /></template>上传 ZIP</n-button
                  ><n-button
                    v-if="session.cloudflareEnabled"
                    size="small"
                    quaternary
                    type="error"
                    @click="removeDNS(s)"
                    >删除解析</n-button
                  ><n-button
                    size="small"
                    quaternary
                    type="error"
                    @click="removeSite(s)"
                    ><template #icon><app-icon name="lucide:trash-2" /></template>删除站点</n-button
                  >
                </div>
              </td>
            </tr>
          </tbody>
        </table>
      </div>
      <n-empty
        v-else
        class="empty"
        :description="
          search ? '未找到匹配的站点' : '还没有站点，创建第一个站点开始使用'
        "
    /></n-spin>
    <div class="table-footer">
      共 {{ filtered.length }} 个站点 · 仅显示本控制台管理的配置
    </div>
  </section>
  <n-modal
    v-model:show="show"
    preset="card"
    :title="editing ? '编辑站点' : '创建站点'"
    class="form-modal !mt-30"
    ><form @submit.prevent="confirmSave">
      <n-form-item label="站点名称"
        ><n-input
          v-model:value="form.name"
          maxlength="120"
          placeholder="例如：产品官网" /></n-form-item
      ><n-form-item label="主域名（创建后不可修改）"
        ><n-input
          v-model:value="form.primary_domain"
          :disabled="!!editing"
          placeholder="example.com" /></n-form-item
      ><n-form-item label="站点类型"
        ><n-select
          v-model:value="form.type"
          :options="[
            { label: '302 跳转', value: 'redirect' },
            { label: '静态 HTML', value: 'static' },
          ]" /></n-form-item
      ><n-form-item v-if="form.type === 'redirect'" label="跳转目标 URL"
        ><n-input
          v-model:value="form.redirect_url"
          placeholder="https://target.example.com" /></n-form-item
      ><n-alert v-else type="info" class="mb"
        >保存后可上传 ZIP。目录层级原样保留，不自动寻找 dist 或
        index.html。</n-alert
      ><n-form-item label="Cloudflare SSL（灵活模式）"
        ><n-switch v-model:value="form.ssl"
      /></n-form-item>
      <n-alert type="info" class="mb">启用 Cloudflare 后，新建站点默认开启代理，并将主域名所属整个 Zone 的 SSL 模式设为灵活。关闭开关后，保存时仅同步解析，代理状态按 cloudflare.proxied 配置。未启用 Cloudflare 时，新建站点会跳过同步。</n-alert>
      <div class="form-actions">
        <n-button @click="show = false">取消</n-button
        ><n-button type="primary" attr-type="submit" :loading="busy"
          >保存站点</n-button
        >
      </div>
    </form></n-modal
  >
  <n-modal
    v-model:show="uploadOpen"
    preset="card"
    title="上传静态站点 ZIP"
    class="form-modal !mt-30"
    :mask-closable="!busy"
    ><p>{{ uploadSite?.primary_domain }}</p>
    <n-alert type="warning" class="mb"
      >此次部署会全量覆盖现有文件。请确认 ZIP
      根目录就是你期望发布的目录结构。</n-alert
    ><label class="upload-zone"
      >选择 ZIP 文件<input
        type="file"
        accept=".zip,application/zip"
        :disabled="busy"
        @change="selectFile"
    /></label>
    <p class="muted">
      {{
        file
          ? `${file.name} · ${(file.size / 1024 / 1024).toFixed(2)} MB`
          : "尚未选择文件"
      }}
    </p>
    <div class="form-actions">
      <n-button :disabled="busy" @click="uploadOpen = false">取消</n-button
      ><n-button
        type="primary"
        :disabled="!file"
        :loading="busy"
        @click="upload"
        >上传并部署</n-button
      >
    </div></n-modal
  >
</template>
