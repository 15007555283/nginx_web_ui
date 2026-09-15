<script setup lang="ts">
import { ref, onMounted, computed } from "vue";
import {
  NButton,
  NModal,
  NInput,
  NFormItem,
  NTag,
  NAlert,
  useDialog,
  useMessage,
} from "naive-ui";
import { api } from "../api";
import { useSession } from "../session";
import type { User } from "../types";
import { dateTime } from "../types";
const rows = ref<User[]>([]),
  error = ref(""),
  show = ref(false),
  editing = ref<User | null>(null),
  username = ref(""),
  password = ref(""),
  busy = ref(false),
  dialog = useDialog(),
  message = useMessage(),
  session = useSession();
const canCreateUser = computed(() => session.user?.can_create_users === true);
const protectedUser = (user: User) => !user.can_manage;
async function load() {
  try {
    rows.value = await api<User[]>("/users");
    error.value = "";
  } catch (e) {
    error.value = (e as Error).message;
  }
}
function open(user: User | null) {
  if ((!user && !canCreateUser.value) || (user && protectedUser(user))) return;
  editing.value = user;
  username.value = user?.username || "";
  password.value = "";
  show.value = true;
}
async function save() {
  if (busy.value || (!editing.value && !canCreateUser.value)) return false;
  busy.value = true;
  try {
    await api(
      editing.value ? `/users/${editing.value.id}/password` : "/users",
      editing.value ? "PUT" : "POST",
      editing.value
        ? { password: password.value }
        : { username: username.value, password: password.value },
    );
    show.value = false;
    message.success(
      editing.value ? "密码已重置，相关会话已失效" : "用户已创建",
    );
    await load();
  } catch (e) {
    message.error((e as Error).message);
    return false;
  } finally {
    busy.value = false;
  }
}
function confirmSave() {
  if (!editing.value) {
    void save();
    return;
  }
  const d = dialog.warning({
    class: "!mt-30",
    maskClosable: false,
    closeOnEsc: false,
    onClose: () => !d.loading,
    onNegativeClick: () => !d.loading,
    title: "重置用户密码",
    content: `确认重置 ${editing.value.username} 的密码并撤销其所有会话？`,
    positiveText: "确认重置",
    negativeText: "取消",
    onPositiveClick: async () => {
      if (d.loading) return false;
      d.loading = true;
      try { return await save(); }
      finally { d.loading = false; }
    },
  });
}
function remove(u: User) {
  const d = dialog.error({
    class: "!mt-30",
    maskClosable: false,
    closeOnEsc: false,
    onClose: () => !d.loading,
    onNegativeClick: () => !d.loading,
    title: "删除用户",
    content: `确认删除 ${u.username} 并撤销其全部会话？`,
    positiveText: "删除用户",
    negativeText: "取消",
    onPositiveClick: async () => {
      if (d.loading) return false;
      d.loading = true;
      try {
        await api("/users/" + u.id, "DELETE");
        message.success("用户已删除");
        await load();
      } catch (e) {
        message.error((e as Error).message);
        return false;
      } finally { d.loading = false; }
    },
  });
}
onMounted(load);
</script>
<template>
  <n-alert v-if="error" type="error" class="mb"
    >{{ error }} <n-button text @click="load">重试</n-button></n-alert
  >
  <section class="panel no-padding">
    <div class="toolbar">
      <div>
        <h2>管理账户</h2>
        <span class="muted">按当前账户权限管理用户；至少保留一个账户。</span>
      </div>
      <n-button v-if="canCreateUser" type="primary" @click="open(null)"><template #icon><app-icon name="lucide:plus" /></template>新增用户</n-button>
    </div>
    <div class="table-scroll">
      <table>
        <thead>
          <tr>
            <th>用户</th>
            <th>权限</th>
            <th>创建时间</th>
            <th class="right">操作</th>
          </tr>
        </thead>
        <tbody>
          <tr v-for="u in rows" :key="u.id">
            <td>
              <strong>{{ u.username }}</strong>
              <n-tag
                v-if="session.user?.id === u.id"
                size="small"
                :bordered="false"
                >当前用户</n-tag
              >
            </td>
            <td>
              <n-tag type="success" size="small" :bordered="false"
                >管理权限</n-tag
              >
            </td>
            <td class="muted">{{ dateTime(u.created_at) }}</td>
            <td>
              <div class="row-actions">
                <n-button v-if="!protectedUser(u)" size="small" quaternary @click="open(u)"
                  ><template #icon><app-icon name="lucide:key-round" /></template>重置密码</n-button
                ><n-button
                  size="small"
                  type="error"
                  quaternary
                  :disabled="rows.length <= 1 || protectedUser(u)"
                  @click="remove(u)"
                  ><template #icon><app-icon name="lucide:trash-2" /></template>删除</n-button
                >
              </div>
            </td>
          </tr>
        </tbody>
      </table>
    </div>
  </section>
  <n-modal
    v-model:show="show"
    preset="card"
    :title="editing ? '重置密码' : '新增用户'"
    class="form-modal !mt-30"
    ><form @submit.prevent="confirmSave">
      <n-form-item label="用户名"
        ><n-input
          v-model:value="username"
          :disabled="!!editing"
          autocomplete="off"
          placeholder="3–64 位字母、数字或 _ . -" /></n-form-item
      ><n-form-item label="密码（10–72 字节）"
        ><n-input
          v-model:value="password"
          type="password"
          autocomplete="new-password"
          show-password-on="click"
      /></n-form-item>
      <div class="form-actions">
        <n-button @click="show = false">取消</n-button
        ><n-button type="primary" attr-type="submit" :loading="busy">{{
          editing ? "重置密码" : "创建用户"
        }}</n-button>
      </div>
    </form></n-modal
  >
</template>
