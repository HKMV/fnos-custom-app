import { ref, onMounted, onBeforeUnmount } from 'vue'

// 响应式媒体查询：窄屏走卡片布局、宽屏走表格布局
export function useMediaQuery(query) {
  const mql = window.matchMedia(query)
  const matches = ref(mql.matches)
  const onChange = () => {
    matches.value = mql.matches
  }
  onMounted(() => {
    onChange()
    mql.addEventListener('change', onChange)
  })
  onBeforeUnmount(() => mql.removeEventListener('change', onChange))
  return matches
}
