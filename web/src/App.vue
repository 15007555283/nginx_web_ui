<script setup lang="ts">
import {
  NConfigProvider,
  NMessageProvider,
  NDialogProvider,
  NGlobalStyle,
  zhCN,
  dateZhCN,
} from "naive-ui";
import Shell from "./components/Shell.vue";
const theme = {
  common: {
    primaryColor: "#157c65",
    primaryColorHover: "#21937a",
    primaryColorPressed: "#105f4d",
    borderRadius: "8px",
    fontFamily:
      'Inter, -apple-system, BlinkMacSystemFont, "Segoe UI", sans-serif',
  },
};
</script>
<template>
  <n-config-provider
    :theme-overrides="theme"
    :locale="zhCN"
    :date-locale="dateZhCN"
    ><n-global-style /><n-message-provider
      ><n-dialog-provider><Shell /></n-dialog-provider></n-message-provider
  ></n-config-provider>
</template>
