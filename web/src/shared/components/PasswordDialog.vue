<template>
  <Modal :open="open" :title="title" width="360px" @close="$emit('close')">
    <p class="dialog-tip">{{ tip }}</p>
    <form autocomplete="off" novalidate @submit.prevent="submit">
      <input
        v-if="mode === 'change'"
        ref="oldEl"
        v-model="oldPw"
        type="password"
        class="input mb-2.5"
        placeholder="原密码"
        autocomplete="current-password"
      />
      <input
        ref="pwEl"
        v-model="pw1"
        type="password"
        class="input mb-2.5"
        :placeholder="mode === 'login' ? '密码' : '新密码'"
        :autocomplete="mode === 'login' ? 'current-password' : 'new-password'"
      />
      <input
        v-if="mode !== 'login'"
        v-model="pw2"
        type="password"
        class="input mb-2.5"
        placeholder="再输一次"
        autocomplete="new-password"
      />
      <div class="form-err">{{ err }}</div>
      <div class="flex justify-end gap-2.5 mt-1">
        <button type="button" class="btn btn-ghost" @click="$emit('close')">取消</button>
        <button type="submit" class="btn btn-primary" :disabled="busy">{{ mode === 'change' ? '保存' : '确定' }}</button>
      </div>
    </form>
  </Modal>
</template>

<script setup>
import { ref, computed, watch, nextTick } from 'vue'
import Modal from './Modal.vue'
import { request } from '../base'
import { portalState } from '../state'

const props = defineProps({
  open: { type: Boolean, default: false },
  mode: { type: String, default: 'login' }, // login | setup | change
})
const emit = defineEmits(['close', 'success'])

const oldPw = ref('')
const pw1 = ref('')
const pw2 = ref('')
const err = ref('')
const busy = ref(false)
const pwEl = ref(null)
const oldEl = ref(null)

const minLen = computed(() => portalState.value.min_password || 6)
const title = computed(() => {
  if (props.mode === 'login') return '进入管理'
  if (props.mode === 'setup') return '设置管理密码'
  return '修改管理密码'
})
const tip = computed(() => {
  if (props.mode === 'login') return '输入管理密码'
  if (props.mode === 'setup') return `第一次进入，请先设置一个管理密码（至少 ${minLen.value} 位）`
  return '需要先验证原密码'
})

watch(
  () => props.open,
  async (v) => {
    if (!v) return
    oldPw.value = ''
    pw1.value = ''
    pw2.value = ''
    err.value = ''
    busy.value = false
    await nextTick()
    const el = props.mode === 'change' ? oldEl.value : pwEl.value
    if (el) el.focus()
  }
)

async function submit() {
  err.value = ''
  if (props.mode === 'change' && !oldPw.value) {
    err.value = '请输入原密码'
    return
  }
  if (!pw1.value) {
    err.value = props.mode === 'login' ? '请输入密码' : '请输入新密码'
    return
  }
  if (props.mode !== 'login') {
    if (pw1.value !== pw2.value) {
      err.value = '两次输入不一致'
      return
    }
    if (pw1.value.length < minLen.value) {
      err.value = '密码至少 ' + minLen.value + ' 位'
      return
    }
  }
  busy.value = true
  try {
    const j =
      props.mode === 'login'
        ? await request('__portal/login', { method: 'POST', body: { password: pw1.value } })
        : await request('__portal/password', {
            method: 'POST',
            body: props.mode === 'change' ? { old: oldPw.value, password: pw1.value } : { password: pw1.value },
          })
    if (j && j.ok) emit('success')
    else err.value = (j && j.error) || '保存失败'
  } catch (e) {
    err.value = (e && e.message) || '网络错误'
  } finally {
    busy.value = false
  }
}
</script>
