<script setup lang="ts">
import { reactive, shallowRef } from "vue";
import { NAlert, NButton, NFormItem, NInput, NModal } from "naive-ui";
import { api, redirectRuleURL } from "../api";
import type { RedirectRule, Site } from "../types";

const props = defineProps<{ site: Site; rule: RedirectRule }>();
const emit = defineEmits<{ close: []; saved: [] }>();
const draft = reactive({ ...props.rule });
const saving = shallowRef(false);
const error = shallowRef("");

async function save() {
  if (saving.value) return;
  saving.value = true;
  error.value = "";
  try {
    await api(redirectRuleURL(props.site.id, props.rule.path), "PUT", draft);
    emit("saved");
  } catch (e) {
    error.value = (e as Error).message;
  } finally {
    saving.value = false;
  }
}
</script>

<template>
  <n-modal :show="true" preset="card" title="编辑路径" class="form-modal !mt-30"
    :closable="!saving" :mask-closable="!saving" :close-on-esc="!saving" @update:show="emit('close')">
    <form @submit.prevent="save">
      <p class="domain">{{ site.primary_domain }}{{ rule.path }}</p>
      <n-form-item label="来源路径">
        <n-input v-model:value="draft.path" :disabled="saving" placeholder="/10009" />
      </n-form-item>
      <n-form-item label="跳转目标地址">
        <n-input v-model:value="draft.target" :disabled="saving" placeholder="https://target.example.com" />
      </n-form-item>
      <n-alert v-if="error" type="error">{{ error }}</n-alert>
      <div class="form-actions">
        <n-button :disabled="saving" @click="emit('close')">取消</n-button>
        <n-button type="primary" attr-type="submit" :loading="saving">保存路径</n-button>
      </div>
    </form>
  </n-modal>
</template>
