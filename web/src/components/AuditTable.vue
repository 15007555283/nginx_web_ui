<script setup lang="ts">
import { NTag, NEmpty } from "naive-ui";
import type { Audit } from "../types";
import { dateTime, actionLabels } from "../types";
defineProps<{ items: Audit[] }>();
</script>
<template>
  <div v-if="items.length" class="table-scroll">
    <table>
      <thead>
        <tr>
          <th>时间</th>
          <th>操作</th>
          <th>用户 / IP</th>
          <th>目标</th>
          <th>结果</th>
        </tr>
      </thead>
      <tbody>
        <tr v-for="(item, index) in items" :key="index">
          <td class="nowrap muted">{{ dateTime(item.time) }}</td>
          <td>{{ actionLabels[item.action] || item.action }}</td>
          <td>
            {{ item.user }}<small class="cell-note">{{ item.ip }}</small>
          </td>
          <td class="target-cell">
            {{ item.target
            }}<small v-if="item.error" class="cell-note error-text">{{
              item.error
            }}</small>
          </td>
          <td>
            <n-tag
              :type="item.success ? 'success' : 'error'"
              size="small"
              :bordered="false"
              >{{ item.success ? "成功" : "失败" }}</n-tag
            >
          </td>
        </tr>
      </tbody>
    </table>
  </div>
  <n-empty v-else description="暂无操作记录" class="empty" />
</template>
