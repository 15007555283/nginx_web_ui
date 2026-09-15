<script setup lang="ts">
import { ref, onMounted } from "vue";
import { NButton, NPagination, NSpin, NAlert } from "naive-ui";
import { api } from "../api";
import type { AuditPage } from "../types";
import AuditTable from "../components/AuditTable.vue";
const page = ref(1),
  data = ref<AuditPage>({ items: [], total: 0, page: 1, page_size: 20 }),
  busy = ref(false),
  error = ref("");
async function load() {
  busy.value = true;
  try {
    data.value = await api<AuditPage>(
      `/audit-logs?page=${page.value}&page_size=20`,
    );
    error.value = "";
  } catch (e) {
    error.value = (e as Error).message;
  } finally {
    busy.value = false;
  }
}
function change(value: number) {
  page.value = value;
  void load();
}
onMounted(load);
</script>
<template>
  <n-alert v-if="error" type="error" class="mb">{{ error }}</n-alert>
  <section class="panel no-padding">
    <div class="toolbar">
      <h2>
        操作记录 <span class="muted small">{{ data.total }} 条</span>
      </h2>
      <n-button :loading="busy" @click="load">刷新</n-button>
    </div>
    <n-spin :show="busy"><AuditTable :items="data.items" /></n-spin>
    <div class="pagination">
      <n-pagination
        :page="page"
        :item-count="data.total"
        :page-size="20"
        @update:page="change"
      />
    </div>
  </section>
</template>
