<template>
  <div class="app-shell">
    <ListView v-if="route.name === 'list'" />
    <FormView v-else :key="route.name + ':' + (route.id || '')" :id="route.id" :is-edit="route.name === 'edit'" />
    <ToastHost />
  </div>
</template>

<script setup>
import { route } from './router'
import ListView from './views/ListView.vue'
import FormView from './views/FormView.vue'
import ToastHost from '../shared/components/ToastHost.vue'
</script>
