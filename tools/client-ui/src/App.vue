<script setup lang="ts">
import { onMounted, onUnmounted, ref, watch } from 'vue'
import { useWindowStore } from './core/windows/windowStore'
import { WINDOW_REGISTRY } from './core/windows/windowRegistry'
import GameWindow from './core/windows/GameWindow.vue'
import DevDock from './core/dev/DevDock.vue'
import { useCharSelectStore, type CharSelectDataPayload } from './features/charselect/charSelectStore'
import { xelion } from './core/bridge/xelion'
import skinUrl from './assets/skin.png'
import monsterpediaIcon from './assets/icons/monsterpedia.png'

const store = useWindowStore()
const charSelectStore = useCharSelectStore()

const pediaToast = ref<string | null>(null)
let pediaToastTimer: ReturnType<typeof setTimeout> | null = null
let lastPediaToastTs = 0

function onKeyDown(e: KeyboardEvent) {
  if (e.key === 'Escape') {
    store.closeTop()
  } else if (e.key === 'F9') {
    store.toggleDevDock()
  }
}

let offDevToggle: (() => void) | null = null
let offUiEscape: (() => void) | null = null
let offAttendanceToggle: (() => void) | null = null
let offMonsterpediaToggle: (() => void) | null = null
let offCharSelectData: (() => void) | null = null
let offCharSelectSelect: (() => void) | null = null
let offCharSelectHide: (() => void) | null = null
let offMonsterpediaSync: (() => void) | null = null

watch(
  () => store.openWindows.filter((w) => w.id !== 'charselect').length,
  (openCount) => {
    xelion.send('ui:windowState', { openCount })
  },
  { immediate: true },
)

onMounted(() => {
  window.addEventListener('keydown', onKeyDown)
  offDevToggle = xelion.on('dev:toggle', () => {
    store.toggleDevDock()
  })
  offUiEscape = xelion.on('ui:escape', () => {
    store.closeTop()
  })
  offAttendanceToggle = xelion.on('attendance:toggle', () => {
    const meta = WINDOW_REGISTRY.attendance
    store.toggle(meta.id, meta.title, meta.defaultWidth)
  })
  offMonsterpediaToggle = xelion.on('monsterpedia:toggle', () => {
    const meta = WINDOW_REGISTRY.monsterpedia
    store.toggle(meta.id, meta.title, meta.defaultWidth)
  })
  offCharSelectData = xelion.on<CharSelectDataPayload>('charselect:data', (payload) => {
    charSelectStore.setData(payload)
  })
  offCharSelectSelect = xelion.on<{ slot?: number }>('charselect:select', (payload) => {
    if (typeof payload?.slot === 'number' && payload.slot >= 0 && payload.slot < 6) {
      charSelectStore.setSelectedSlot(payload.slot)
      const meta = WINDOW_REGISTRY.charselect
      const x = Math.max(16, window.innerWidth - meta.defaultWidth - 20)
      store.open(meta.id, meta.title, meta.defaultWidth, x, 20)
    } else {
      charSelectStore.setSelectedSlot(null)
      store.close('charselect')
    }
  })
  offCharSelectHide = xelion.on('charselect:hide', () => {
    charSelectStore.setSelectedSlot(null)
    store.close('charselect')
  })
  offMonsterpediaSync = xelion.on<{ newlySeen?: { mobId: number; name: string; ts: number } }>(
    'monsterpedia:sync',
    (payload) => {
      const ns = payload?.newlySeen
      if (!ns?.name || !ns.ts || ns.ts === lastPediaToastTs) return
      lastPediaToastTs = ns.ts
      pediaToast.value = ns.name
      if (pediaToastTimer) clearTimeout(pediaToastTimer)
      pediaToastTimer = setTimeout(() => {
        pediaToast.value = null
        pediaToastTimer = null
      }, 3200)
    },
  )
  xelion.send('charselect:requestSync', {})
})

onUnmounted(() => {
  window.removeEventListener('keydown', onKeyDown)
  offDevToggle?.()
  offUiEscape?.()
  offAttendanceToggle?.()
  offMonsterpediaToggle?.()
  offCharSelectData?.()
  offCharSelectSelect?.()
  offCharSelectHide?.()
  offMonsterpediaSync?.()
  if (pediaToastTimer) clearTimeout(pediaToastTimer)
})
</script>

<template>
  <div class="fixed inset-0 pointer-events-none">
    <img :src="skinUrl" alt="" class="fixed w-px h-px opacity-0 pointer-events-none" />
    <template v-for="win in store.openWindows" :key="win.id">
      <div
        v-if="WINDOW_REGISTRY[win.id].fullscreen"
        class="fixed inset-0 pointer-events-auto"
        :style="{ zIndex: win.zIndex }"
      >
        <component :is="WINDOW_REGISTRY[win.id].component" />
      </div>
      <GameWindow
        v-else
        :id="win.id"
        :title="win.title"
        :x="win.x"
        :y="win.y"
        :width="win.width"
        :z-index="win.zIndex"
        :image="WINDOW_REGISTRY[win.id].image"
        :show-help="WINDOW_REGISTRY[win.id].showHelp"
      >
        <component :is="WINDOW_REGISTRY[win.id].component" />
      </GameWindow>
    </template>

    <!-- Aviso discreto inferior al registrar un monstruo nuevo en Monstruopedia -->
    <div
      v-if="pediaToast"
      class="fixed bottom-24 left-1/2 -translate-x-1/2 z-[9500] pointer-events-none select-none flex items-center gap-2 px-3.5 py-1.5 rounded-md border border-[#c7a14a]/70 bg-[#0b101b]/90 text-[12px] font-semibold text-slate-100 [text-shadow:0_1px_2px_rgba(0,0,0,0.95)]"
    >
      <img :src="monsterpediaIcon" alt="" class="w-4 h-4 rounded-full object-cover shrink-0" draggable="false" />
      <span>
        <span class="text-[#ffe45e] font-bold">{{ pediaToast }}</span> registrado en la Monstruopedia
      </span>
    </div>

    <DevDock />
  </div>
</template>
