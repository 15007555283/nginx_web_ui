import { defineStore } from "pinia";
import { ref } from "vue";
import { api } from "./api";
import type { User } from "./types";
export const useSession = defineStore("session", () => {
  const user = ref<User | null>(null);
  const initialized = ref<boolean | null>(null);
  async function status() {
    initialized.value = (
      await api<{ initialized: boolean }>("/system/status")
    ).initialized;
  }
  async function login(username: string, password: string) {
    user.value = await api<User>("/auth/login", "POST", { username, password });
  }
  async function me() {
    user.value = await api<User>("/auth/me");
  }
  async function logout() {
    await api("/auth/logout", "POST");
    user.value = null;
  }
  return { user, initialized, status, login, me, logout };
});
