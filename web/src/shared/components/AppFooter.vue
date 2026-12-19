<template>
  <footer class="footer">
    <span class="footer-title">扩展图标管理</span>
    <span class="sep" aria-hidden="true">·</span>
    <a href="https://github.com/HKMV/fnos-custom-app" target="_blank" rel="noopener noreferrer">HKMV/fnos-custom-app</a>
    <span class="sep" aria-hidden="true">·</span>
    <span>基于 <a href="https://github.com/FNOSP/App.Bin.customIcon" target="_blank" rel="noopener noreferrer">FNOSP/App.Bin.customIcon</a> 优化</span>
    <span class="sep" aria-hidden="true">·</span>
    <span class="footer-mode" :title="'当前访问方式：' + origin">{{ mode }}</span>
    <template v-if="ver">
      <span class="sep" aria-hidden="true">·</span>
      <span class="footer-ver" title="当前安装的版本">{{ ver }}</span>
    </template>
  </footer>
</template>

<script setup>
import { computed, onMounted } from 'vue'
import { loadPortalState, portalState, versionLabel, modeLabel } from '../state'

const origin = location.origin
const mode = computed(() => modeLabel())
const ver = computed(() => versionLabel())

onMounted(() => {
  if (!portalState.value.version) loadPortalState()
})
</script>
