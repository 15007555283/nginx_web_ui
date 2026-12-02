<script setup lang="ts">
import { reactive, shallowRef } from "vue";
import { NAlert, NButton, NCheckbox, NFormItem, NInput, NModal } from "naive-ui";
import { api, redirectRuleURL } from "../api";
import { redirectRulePath } from "../redirectSource";
import type { RedirectRule, Site } from "../types";

const props = defineProps<{ site: Site; rule: RedirectRule | null }>();
const emit = defineEmits<{ close: []; saved: []; settings: [] }>();
const draft = reactive({
  name: props.rule?.name || props.site.name,
  path: props.rule?.path ?? "",
  target: props.rule?.target ?? props.site.redirect_url,
  preserve_query: (props.rule ? props.rule.preserve_query : props.site.preserve_query) ?? false,
});
const saving = shallowRef(false);
const error = shallowRef("");

async function save() {
  if (saving.value) return;
  saving.value = true;
  error.value = "";
  try {
    if (props.rule) {
      await api(redirectRuleURL(props.site.id, props.rule.path), "PUT", {
        ...draft, path: redirectRulePath(draft.path, props.site),
      });
    } else {
      await api("/sites/" + props.site.id + "/default-redirect", "PUT", { name: draft.name, target: draft.target, preserve_query: draft.preserve_query });
    }
    emit("saved");
  } catch (e) {
    error.value = (e as Error).message;
  } finally {
    saving.value = false;
  }
}
</script>

<template>
  <n-modal :show="true" preset="card" title="编辑站点" class="form-modal !mt-30"
    :closable="!saving" :mask-closable="!saving" :close-on-esc="!saving" @update:show="emit('close')">
    <form @submit.prevent="save">
      <p class="domain">{{ site.primary_domain }}{{ rule?.path }}</p>
      <n-form-item label="站点名称">
        <n-input v-model:value="draft.name" :disabled="saving" maxlength="120" placeholder="例如：10009_PWA" />
      </n-form-item>
      <n-form-item v-if="rule" label="来源路径（可粘贴本站链接）">
        <n-input v-model:value="draft.path" :disabled="saving" placeholder="/10009" />
      </n-form-item>
      <n-form-item label="跳转目标地址">
        <n-input v-model:value="draft.target" :disabled="saving" placeholder="https://target.example.com" />
      </n-form-item>
      <n-checkbox v-model:checked="draft.preserve_query" :disabled="saving" class="mb">保留查询参数</n-checkbox>
      <n-alert v-if="error" type="error">{{ error }}</n-alert>
      <div class="form-actions">
        <n-button quaternary :disabled="saving" @click="emit('settings')">域名设置</n-button>
        <n-button :disabled="saving" @click="emit('close')">取消</n-button>
        <n-button type="primary" attr-type="submit" :loading="saving" :disabled="!draft.name.trim()">保存站点</n-button>
      </div>
    </form>
  </n-modal>
</template>
