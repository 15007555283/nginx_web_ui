<script setup lang="ts">
import { ref, shallowRef, reactive, computed, h, onMounted, type VNode } from "vue";
import {
  NButton,
  NCheckbox,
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
import { api, APIError, redirectRuleURL } from "../api";
import { useSession } from "../session";
import RedirectFields from "../components/RedirectFields.vue";
import RedirectPathEditor from "../components/RedirectPathEditor.vue";
import type { RedirectRule, Site, SiteInput } from "../types";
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
  preserve_query: true,
  redirect_rules: [],
  ssl: true,
});
const form = reactive<SiteInput>(initial());
const pendingDNS = ref<{ id: string; domain: string }[]>([]);
const retryingDNS = ref("");
const editingRow = shallowRef<{ site: Site; rule: RedirectRule | null } | null>(null);
const filtered = computed(() => {
  const entries: { site: Site; rule: RedirectRule | null; order: number }[] = [];
  const query = search.value.trim().toLowerCase();
  for (const site of rows.value) {
    if (filter.value !== "all" && site.type !== filter.value) continue;
    const rules = site.type === "redirect" ? site.redirect_rules ?? [] : [];
    const created = Date.parse(site.created_at) * 1000;
    if (!rules.length || site.redirect_url) entries.push({ site, rule: null, order: site.sort_order || created });
    rules.forEach((rule, i) => entries.push({ site, rule, order: rule.sort_order || created + i + 1 }));
  }
  return entries.filter(({ site, rule }) =>
    ((rule?.name || site.name) + " " + site.primary_domain + (rule?.path ?? "")).toLowerCase().includes(query),
  ).sort((a, b) => b.order - a.order);
});
const uploadSite = ref<Site | null>(null),
  file = ref<File | null>(null),
  uploadOpen = ref(false);
const creatingRedirect = computed(() => !editing.value && form.type === "redirect");
const sourceAddress = computed(() => {
  const address = form.primary_domain.trim().replace(/^https?:\/\//i, "");
  const slash = address.indexOf("/");
  return {
    domain: (slash < 0 ? address : address.slice(0, slash)).toLowerCase(),
    path: slash < 0 ? "" : address.slice(slash),
  };
});
const appendTo = computed(() => creatingRedirect.value
  ? rows.value.find(s => s.type === "redirect" && s.primary_domain === sourceAddress.value.domain)
  : undefined);
async function load() {
  loading.value = true;
  error.value = "";
  try {
    const [sites, cleanups] = await Promise.all([
      api<Site[]>("/sites"), api<{ id: string; domain: string }[]>("/sites/dns-cleanups"),
    ]);
    pendingDNS.value = cleanups;
    rows.value = sites;
  } catch (e) {
    error.value = (e as Error).message;
  } finally {
    loading.value = false;
  }
}
function edit(s: Site | null) {
  editingRow.value = null;
  editing.value = s;
  Object.assign(
    form,
    s
      ? {
          name: s.name,
          primary_domain: s.primary_domain,
          type: s.type,
          redirect_url: s.redirect_url,
          preserve_query: s.redirect_url ? s.preserve_query : true,
          redirect_rules: (s.redirect_rules ?? []).map(rule => ({ ...rule, name: rule.name || s.name })),
          ssl: s.ssl ?? false,
        }
      : initial(),
  );
  show.value = true;
}
function editRow(s: Site, rule: RedirectRule | null) {
  if (s.redirect_rules?.length) editingRow.value = { site: s, rule };
  else edit(s);
}
async function save() {
  if (busy.value) return false;
  busy.value = true;
  try {
    const previousRules = editing.value?.redirect_rules ?? [];
    const rulesChanged = form.redirect_rules.length !== previousRules.length ||
      form.redirect_rules.some((rule, i) => {
        const previous = previousRules[i];
        return rule.path !== previous.path || rule.target !== previous.target ||
          !!rule.preserve_query !== !!previous.preserve_query ||
          rule.name !== (previous.name || editing.value?.name);
      });
    const body = {
      ...form,
      preserve_query: form.type === "redirect" && !!form.redirect_url && form.preserve_query,
      // 只改站点设置时让服务端沿用最新规则，避免覆盖其他窗口的路径修改。
      redirect_rules: editing.value && !rulesChanged ? undefined : form.redirect_rules.map(rule => ({
        ...rule, name: rule.name?.trim() || form.name.trim(),
      })),
      // 新建时由服务端按 Cloudflare 配置决定是否启用灵活模式。
      ssl: !editing.value && form.ssl ? undefined : form.ssl,
    };
    if (creatingRedirect.value) {
      const { domain, path } = sourceAddress.value;
      body.primary_domain = domain;
      body.name = form.name.trim() || domain;
      if (path) {
        body.redirect_rules = [{ name: body.name, path, target: form.redirect_url, preserve_query: form.preserve_query }];
        body.redirect_url = "";
        body.preserve_query = false;
      }
    }
    await api(
      editing.value ? "/sites/" + editing.value.id + "?confirm_version=" + encodeURIComponent(editing.value.updated_at) : "/sites",
      editing.value ? "PUT" : "POST",
      body,
    );
    show.value = false;
    message.success("站点已保存");
    await load();
  } catch (e) {
    if (e instanceof APIError && e.data && typeof e.data === "object" && "id" in e.data) {
      edit(e.data as Site);
      await load();
    }
    message.error((e as Error).message);
    return false;
  } finally {
    busy.value = false;
  }
}
function confirmSave() {
  const s = editing.value;
  if (s?.redirect_rules?.length && form.type === "redirect" && !form.redirect_rules.length && !form.redirect_url) {
    confirmFinalRemoval(s, "/sites/" + s.id, "PUT", { ...form });
    return;
  }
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
function confirmDelete(title: string, content: string | (() => VNode), action: () => Promise<void>) {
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
      await api("/sites/" + s.id + "?confirm_version=" + encodeURIComponent(s.updated_at), "DELETE");
      if (editing.value?.id === s.id) show.value = false;
      message.success("站点已删除");
      await load();
    },
  );
}
function removeRow(s: Site, rule: RedirectRule | null) {
  if (!s.redirect_rules?.length) {
    removeSite(s);
    return;
  }
  if (rule && s.redirect_rules.length === 1 && !s.redirect_url) {
    confirmFinalRemoval(s, redirectRuleURL(s.id, rule.path), "DELETE");
    return;
  }
  const url = rule ? redirectRuleURL(s.id, rule.path) : "/sites/" + s.id + "/default-redirect";
  const address = s.primary_domain + (rule?.path ?? "（默认跳转）");
  confirmDelete("删除站点", `删除「${rule?.name || s.name}」的跳转 ${address}？同域名的其他跳转和 Cloudflare 解析会保留。`, async () => {
    await api(url, "DELETE");
    message.success("站点已删除");
    await load();
  });
}
function confirmFinalRemoval(s: Site, url: string, method: "DELETE" | "PUT", body?: SiteInput) {
  const deleteDNS = shallowRef(session.cloudflareEnabled);
  confirmDelete("删除站点", () => h("div", [
    h("p", `${s.primary_domain} 的路径将全部移除，且没有默认跳转。本地 Nginx 配置和站点记录将被删除。`),
    session.cloudflareEnabled && h(NCheckbox, {
      checked: deleteDNS.value,
      "onUpdate:checked": (checked: boolean) => { deleteDNS.value = checked; },
    }, { default: () => "同时清理 Cloudflare 中指向本源站的解析" }),
  ]), async () => {
    const params = new URLSearchParams({ confirm_version: s.updated_at, delete_dns: String(deleteDNS.value) });
    const result = await api<{ site_deleted: boolean; dns_status: string; dns_error?: string } | null>(
      url + (url.includes("?") ? "&" : "?") + params, method, body,
    );
    if (method === "PUT") show.value = false;
    if (result?.dns_status === "pending") {
      message.warning("本地站点已删除，Cloudflare 清理待重试。" + result.dns_error);
    } else if (result?.dns_status === "deleted") {
      message.success("本地站点已删除，Cloudflare 解析已清理");
    } else {
      message.success(result?.site_deleted ? "本地站点已删除，Cloudflare 解析保留" : "路径已删除");
    }
    await load();
  });
}
async function retryDNS(id: string) {
  if (retryingDNS.value) return;
  retryingDNS.value = id;
  try {
    await api("/sites/dns-cleanups/" + id, "DELETE");
    message.success("DNS 清理任务已结束");
    await load();
  } catch (e) {
    message.error((e as Error).message);
  } finally {
    retryingDNS.value = "";
  }
}
function onRowSaved() {
  editingRow.value = null;
  message.success("站点已保存");
  void load();
}
function removeDNS(s: Site) {
  confirmDelete(
    "删除 Cloudflare 解析",
    `删除 ${s.primary_domain} 指向本源站的 DNS 记录？本地站点和路径规则会保留。需要恢复解析时，可直接重新保存站点。`,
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
  <n-alert v-for="task in pendingDNS" :key="task.id" type="warning" class="mb">
    {{ task.domain }} 的本地配置已删除，Cloudflare 解析待清理。
    <n-button size="small" :loading="retryingDNS === task.id" :disabled="!!retryingDNS" @click="retryDNS(task.id)">重试 DNS 清理</n-button>
  </n-alert>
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
          placeholder="搜索名称、域名或路径"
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
              <th>站点 / 来源地址</th>
              <th>类型</th>
              <th>状态</th>
              <th>目标 / 更新时间</th>
              <th class="right">操作</th>
            </tr>
          </thead>
          <tbody>
            <tr v-for="{ site: s, rule } in filtered" :key="s.id + ':' + (rule?.path ?? '')">
              <td>
                <strong>{{ rule?.name || s.name }}</strong>
                <div class="domain">{{ s.primary_domain }}{{ rule?.path }}</div>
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
                <template v-if="s.type === 'redirect'">
                  <span v-if="rule">{{ rule.target }}</span>
                  <span v-else-if="s.redirect_url">{{ s.redirect_rules?.length ? '默认跳转 · ' : '' }}{{ s.redirect_url }}</span>
                  <span v-else class="muted">暂无跳转规则 · 返回 404</span>
                </template>
                <span v-else class="muted">ZIP 全量部署</span>
                <small class="cell-note">{{ dateTime(s.updated_at) }}</small>
              </td>
              <td>
                <div class="row-actions">
                  <n-button size="small" quaternary @click="editRow(s, rule)"
                    ><template #icon><app-icon name="lucide:pencil" /></template>编辑</n-button
                  ><n-button
                    v-if="s.type === 'static'"
                    size="small"
                    quaternary
                    type="primary"
                    @click="choose(s)"
                    ><template #icon><app-icon name="lucide:upload" /></template>上传 ZIP</n-button
                  ><n-button
                    v-if="session.cloudflareEnabled && !s.redirect_rules?.length"
                    size="small"
                    quaternary
                    type="error"
                    @click="removeDNS(s)"
                    >删除解析</n-button
                  ><n-button
                    size="small"
                    quaternary
                    type="error"
                    @click="removeRow(s, rule)"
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
      显示 {{ filtered.length }} 条记录
    </div>
  </section>
  <RedirectPathEditor v-if="editingRow" :site="editingRow.site" :rule="editingRow.rule"
    @close="editingRow = null" @saved="onRowSaved" @settings="edit(editingRow.site)" />
  <n-modal
    v-model:show="show"
    preset="card"
    :title="editing?.redirect_rules?.length ? '域名设置' : editing ? '编辑站点' : '创建站点'"
    class="form-modal !mt-30"
    ><form @submit.prevent="confirmSave">
      <n-form-item label="站点类型"
        ><n-select
          v-model:value="form.type"
          :options="[
            { label: '302 跳转', value: 'redirect' },
            { label: '静态 HTML', value: 'static' },
          ]" /></n-form-item>
      <n-form-item :label="creatingRedirect ? '来源地址（域名或域名/路径）' : '主域名（创建后不可修改）'">
        <n-input v-model:value="form.primary_domain" :disabled="!!editing"
          :placeholder="creatingRedirect ? 'example.com/10009' : 'example.com'" />
      </n-form-item>
      <n-alert v-if="appendTo" type="info" class="mb">此站点共用 {{ appendTo.primary_domain }} 的 Nginx 配置和域名解析。</n-alert>
      <n-form-item :label="creatingRedirect ? '站点名称（选填）' : '站点名称'">
        <n-input v-model:value="form.name" maxlength="120"
          :placeholder="creatingRedirect ? '默认使用域名' : '例如：产品官网'" />
      </n-form-item>
      <template v-if="creatingRedirect">
        <n-form-item label="跳转目标地址">
          <n-input v-model:value="form.redirect_url" placeholder="https://target.example.com" />
        </n-form-item>
        <n-checkbox v-model:checked="form.preserve_query" class="mb">保留查询参数</n-checkbox>
      </template>
      <RedirectFields v-else-if="form.type === 'redirect'"
        v-model:fallback="form.redirect_url"
        v-model:preserve-query="form.preserve_query"
        v-model:rules="form.redirect_rules"
      /><n-alert v-else type="info" class="mb"
        >保存后可上传 ZIP。目录层级原样保留，不自动寻找 dist 或
        index.html。</n-alert
      ><n-form-item v-if="!appendTo" label="Cloudflare SSL（灵活模式）"
        ><n-switch v-model:value="form.ssl"
      /></n-form-item>
      <n-alert v-if="!appendTo" type="info" class="mb">所有路径共用主域名的解析。启用 Cloudflare 后，新建站点或域名级设置变更时会同步。开启灵活模式会启用代理，并修改整个 Zone 的 SSL 模式。</n-alert>
      <div v-if="editing?.redirect_rules?.length" class="button-row">
        <n-button v-if="session.cloudflareEnabled" size="small" :disabled="busy" @click="removeDNS(editing)">删除解析</n-button>
        <n-button size="small" type="error" :disabled="busy" @click="removeSite(editing)">删除整个站点</n-button>
      </div>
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
