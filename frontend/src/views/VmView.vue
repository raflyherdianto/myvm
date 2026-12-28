<script setup lang="ts">
import { computed } from 'vue'
import { useRoute } from 'vue-router'
import VmDetail from '@/components/VmDetail.vue'
import { useFleet } from '@/stores/fleet'
import NotFoundView from './NotFoundView.vue'
const route = useRoute()
const fleet = useFleet()
const id = String(route.params.vm)
const vm = computed(() => fleet.vmById(id))
</script>

<template>
  <VmDetail v-if="vm" :vm="vm" />
  <NotFoundView v-else />
</template>
