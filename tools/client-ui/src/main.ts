import { createApp } from 'vue'
import { createPinia } from 'pinia'
import App from './App.vue'
import './style.css'
import { installFocusBridge } from './core/bridge/focus'

installFocusBridge()

const app = createApp(App)
app.use(createPinia())
app.mount('#app')
