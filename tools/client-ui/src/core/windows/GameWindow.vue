<script setup lang="ts">
import { ref } from 'vue'
import { useWindowStore } from './windowStore'
import type { WindowId } from './windowRegistry'

const props = defineProps<{
  id: WindowId
  title: string
  x: number
  y: number
  width: number
  zIndex: number
}>()

const store = useWindowStore()
const dragging = ref(false)
let dragOffsetX = 0
let dragOffsetY = 0

function onTitlePointerDown(e: MouseEvent) {
  if (e.button !== 0) return
  store.focus(props.id)
  dragging.value = true
  dragOffsetX = e.clientX - props.x
  dragOffsetY = e.clientY - props.y

  const onMove = (ev: MouseEvent) => {
    if (!dragging.value) return
    store.move(props.id, ev.clientX - dragOffsetX, ev.clientY - dragOffsetY)
  }
  const onUp = () => {
    dragging.value = false
    window.removeEventListener('mousemove', onMove)
    window.removeEventListener('mouseup', onUp)
  }
  window.addEventListener('mousemove', onMove)
  window.addEventListener('mouseup', onUp)
}
</script>

<template>
  <section
    class="fixed rounded-lg border border-amber-400/50 bg-[#0d111a]/95 shadow-2xl shadow-black/80 text-slate-100 pointer-events-auto"
    :style="{
      left: `${x}px`,
      top: `${y}px`,
      width: `${width}px`,
      zIndex,
    }"
    @mousedown="store.focus(id)"
  >
    <header
      class="flex items-center justify-between px-3 py-2 border-b border-amber-400/30 bg-gradient-to-r from-[#1a2234] to-[#121826] rounded-t-lg cursor-move"
      @mousedown="onTitlePointerDown"
    >
      <span class="text-sm font-semibold tracking-wide text-amber-200">{{ title }}</span>
      <button
        type="button"
        class="w-6 h-6 flex items-center justify-center rounded text-slate-300 hover:bg-red-500/80 hover:text-white transition-colors"
        title="Cerrar (ESC)"
        @mousedown.stop
        @click="store.close(id)"
      >
        ×
      </button>
    </header>

    <div class="p-3.5">
      <slot />
    </div>
  </section>
</template>
