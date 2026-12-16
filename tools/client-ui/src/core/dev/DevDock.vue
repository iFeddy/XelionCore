<script setup lang="ts">
import { useWindowStore } from '../windows/windowStore'
import { WINDOW_REGISTRY, type WindowId } from '../windows/windowRegistry'
import { xelion } from '../bridge/xelion'

const store = useWindowStore()

const items: { id: WindowId; label: string }[] = [
  { id: 'demo', label: 'Demo IPC' },
  { id: 'shop', label: 'Item Mall' },
  { id: 'pet', label: 'Mascotas' },
  { id: 'attendance', label: 'Asistencia' },
  { id: 'charselect', label: 'Info PJ' },
  { id: 'monsterpedia', label: 'Monstruopedia' },
]

function toggle(id: WindowId) {
  const meta = WINDOW_REGISTRY[id]
  if (id === 'charselect') {
    const x = Math.max(16, window.innerWidth - meta.defaultWidth - 20)
    if (store.openWindows.some((w) => w.id === id)) {
      store.close(id)
    } else {
      store.open(meta.id, meta.title, meta.defaultWidth, x, 20)
    }
    return
  }
  store.toggle(meta.id, meta.title, meta.defaultWidth)
}
</script>

<template>
  <aside
    v-if="store.devDockVisible"
    class="fixed bottom-4 left-4 z-[9999] flex items-center gap-2 px-3 py-2 rounded-lg border border-amber-400/40 bg-[#0b0f18]/92 shadow-xl pointer-events-auto"
  >
    <span class="text-[11px] font-bold uppercase tracking-wider text-amber-300 pr-2 border-r border-slate-700">
      Xelion UI {{ xelion.isNative ? '(UL 2.0)' : '(Mock)' }}
    </span>

    <button
      v-for="item in items"
      :key="item.id"
      type="button"
      class="px-2.5 py-1 text-xs font-medium rounded bg-slate-800 hover:bg-amber-500/20 hover:text-amber-200 border border-slate-700 hover:border-amber-400/50 transition-colors"
      @click="toggle(item.id)"
    >
      {{ item.label }}
    </button>

    <button
      type="button"
      class="ml-1 px-1.5 py-1 text-[11px] text-slate-400 hover:text-white"
      title="Ocultar DevDock (F9)"
      @click="store.toggleDevDock()"
    >
      F9
    </button>
  </aside>
</template>
