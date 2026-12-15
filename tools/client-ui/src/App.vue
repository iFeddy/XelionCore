<script setup lang="ts">
import { onMounted, onUnmounted } from 'vue'
import { useWindowStore } from './core/windows/windowStore'
import { WINDOW_REGISTRY } from './core/windows/windowRegistry'
import GameWindow from './core/windows/GameWindow.vue'
import DevDock from './core/dev/DevDock.vue'
import { xelion } from './core/bridge/xelion'
import skinUrl from './assets/skin.png'

const store = useWindowStore()

function onKeyDown(e: KeyboardEvent) {
  if (e.key === 'Escape') {
    store.closeTop()
  } else if (e.key === 'F9') {
    store.toggleDevDock()
  }
}

let offDevToggle: (() => void) | null = null
let offAttendanceToggle: (() => void) | null = null

onMounted(() => {
  window.addEventListener('keydown', onKeyDown)
  offDevToggle = xelion.on('dev:toggle', () => {
    store.toggleDevDock()
  })
  offAttendanceToggle = xelion.on('attendance:toggle', () => {
    const meta = WINDOW_REGISTRY.attendance
    store.toggle(meta.id, meta.title, meta.defaultWidth)
  })
})

onUnmounted(() => {
  window.removeEventListener('keydown', onKeyDown)
  offDevToggle?.()
  offAttendanceToggle?.()
})
</script>

<template>
  <div class="fixed inset-0 pointer-events-none">
    <img :src="skinUrl" alt="" class="fixed w-px h-px opacity-0 pointer-events-none" />
    <GameWindow v-for="win in store.openWindows" :key="win.id" :id="win.id" :title="win.title" :x="win.x" :y="win.y"
      :width="win.width" :z-index="win.zIndex" :image="WINDOW_REGISTRY[win.id].image"
      :show-help="WINDOW_REGISTRY[win.id].showHelp">
      <component :is="WINDOW_REGISTRY[win.id].component" />
    </GameWindow>

    <DevDock />
  </div>
</template>
