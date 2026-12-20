import { createApp } from 'vue'
import { createPinia } from 'pinia'
import App from './App.vue'
import './style.css'
import { installFocusBridge } from './core/bridge/focus'
import skinUrl from './assets/skin.png'

installFocusBridge()

const preloadSkin = new Image()
preloadSkin.src = skinUrl
preloadSkin.decode().catch(() => {})

const app = createApp(App)
app.use(createPinia())
app.mount('#app')
