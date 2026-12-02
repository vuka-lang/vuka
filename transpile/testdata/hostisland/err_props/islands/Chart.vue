<script setup lang="ts">
defineProps<{ points: number[]; title: string; mode?: 'line' | 'bar' }>()
defineEmits<{ pick: [n: number] }>()
</script>

<template><svg /></template>
