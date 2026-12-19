import '@unocss/reset/tailwind.css'
import '../styles/style.css'
import 'virtual:uno.css'
import { createApp } from 'vue'
import AdminApp from './AdminApp.vue'

createApp(AdminApp).mount('#app')
