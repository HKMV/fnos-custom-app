<template>
  <Teleport to="body">
    <Transition name="modal">
      <div v-if="open" class="mask" @mousedown.self="$emit('close')">
        <div class="dialog" role="dialog" aria-modal="true" :aria-label="title || undefined" :style="width ? { maxWidth: width } : undefined">
          <h2 v-if="title" class="dialog-title">{{ title }}</h2>
          <slot />
        </div>
      </div>
    </Transition>
  </Teleport>
</template>

<script setup>
import { watch, onBeforeUnmount } from 'vue'

const props = defineProps({
  open: { type: Boolean, default: false },
  title: { type: String, default: '' },
  width: { type: String, default: '' },
})
const emit = defineEmits(['close'])

function onKey(e) {
  if (e.key === 'Escape' && props.open) emit('close')
}

watch(
  () => props.open,
  (v) => {
    if (v) {
      document.addEventListener('keydown', onKey)
      document.documentElement.style.overflow = 'hidden'
    } else {
      document.removeEventListener('keydown', onKey)
      document.documentElement.style.overflow = ''
    }
  }
)

onBeforeUnmount(() => {
  document.removeEventListener('keydown', onKey)
  document.documentElement.style.overflow = ''
})
</script>
