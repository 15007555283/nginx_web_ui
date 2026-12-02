<script setup lang="ts">
import { NButton, NCheckbox, NDynamicInput, NFormItem, NInput } from "naive-ui";
import type { RedirectRule } from "../types";

const fallback = defineModel<string>("fallback", { required: true });
const preserveQuery = defineModel<boolean>("preserveQuery", { required: true });
const rules = defineModel<RedirectRule[]>("rules", { required: true });
const emptyRule = (): RedirectRule => ({ path: "", target: "", preserve_query: true });
</script>

<template>
  <n-form-item label="默认跳转地址">
    <n-input v-model:value="fallback" placeholder="https://target.example.com" />
  </n-form-item>
  <p class="muted hint">未匹配路径时使用默认地址。留空时，只有下方配置的路径会跳转，其他路径返回 404。</p>
  <n-checkbox v-if="fallback" v-model:checked="preserveQuery" class="mb">默认跳转保留查询参数</n-checkbox>
  <n-form-item label="路径规则（可粘贴本站链接，只匹配路径）">
    <div class="rules">
      <n-dynamic-input v-model:value="rules" :on-create="emptyRule">
        <template #create-button-default>添加路径规则</template>
        <template #default="{ index }">
          <div class="rule-fields">
            <label>站点名称<n-input v-model:value="rules[index].name" maxlength="120" placeholder="默认沿用站点名称" /></label>
            <label>来源路径<n-input v-model:value="rules[index].path" placeholder="/10009" /></label>
            <label>跳转地址<n-input v-model:value="rules[index].target" placeholder="https://target.example.com/page" /></label>
            <n-checkbox v-model:checked="rules[index].preserve_query" class="query-option">保留查询参数</n-checkbox>
          </div>
        </template>
        <template #action="{ index, remove }">
          <n-button quaternary type="error" size="small" :aria-label="`移除第 ${index + 1} 条路径`" @click="remove(index)">移除</n-button>
        </template>
      </n-dynamic-input>
      <n-button v-if="rules.length" dashed block @click="rules = [...rules, emptyRule()]">添加路径规则</n-button>
    </div>
  </n-form-item>
</template>

<style scoped>
.hint { margin: -12px 0 16px; }
.rules, .rule-fields { display: grid; gap: 8px; width: 100%; min-width: 0; }
.rule-fields { grid-template-columns: minmax(0, 1fr) minmax(0, 1fr) minmax(0, 2fr); }
.rule-fields label { min-width: 0; }
.query-option { grid-column: 1 / -1; }
@media (max-width: 520px) {
  .rule-fields { grid-template-columns: 1fr; }
}
</style>
