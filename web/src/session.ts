import { defineStore } from "pinia";
import { ref, shallowRef } from "vue";
import { api } from "./api";
import type { User } from "./types";
export const useSession = defineStore("session", () => {
  const user = ref<User | null>(null);
  const initialized = ref<boolean | null>(null);
  const cloudflareEnabled = shallowRef(false);
  async function status() {
    const result = await api<{ initialized: boolean; cloudflare_enabled: boolean }>("/system/status");
    initialized.value = result.initialized;
    cloudflareEnabled.value = result.cloudflare_enabled;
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
  return { user, initialized, cloudflareEnabled, status, login, me, logout };
});
