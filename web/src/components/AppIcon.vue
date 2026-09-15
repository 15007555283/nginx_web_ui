<script setup lang="ts">
import { Icon } from '@iconify/vue/offline'
import '../icons'

const props = withDefaults(defineProps<{ name: string; size?: number }>(), {
  size: 18,
})
</script>

<template>
  <Icon :icon="props.name" :width="size" :height="size" aria-hidden="true" class="app-icon" />
</template>
