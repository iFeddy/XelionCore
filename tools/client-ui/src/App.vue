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

interface FishingZoneAlertPayload {
  spotId: string
  spotName: string
  map: string
  clickX: number
  clickY: number
  waterZ?: number
  hitWater?: boolean
  hitShore?: boolean
  ts?: number
}

const fishingAlert = ref<FishingZoneAlertPayload | null>(null)

function closeFishingAlert() {
  fishingAlert.value = null
}

function onKeyDown(e: KeyboardEvent) {
  if (e.key === 'Escape') {
    if (fishingAlert.value) {
      closeFishingAlert()
      return
    }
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
let offFishingZoneAlert: (() => void) | null = null

watch(
  () => store.openWindows.filter((w) => w.id !== 'charselect').length + (fishingAlert.value ? 1 : 0),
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
    if (fishingAlert.value) {
      closeFishingAlert()
      return
    }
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
  offFishingZoneAlert = xelion.on<FishingZoneAlertPayload>('fishing:zoneAlert', (payload) => {
    if (!payload?.spotName) return
    fishingAlert.value = payload
  })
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
  offFishingZoneAlert?.()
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

    <!-- Modal de Zona de Pesca (al clickear agua / orilla en mapas con pesca) -->
    <div
      v-if="fishingAlert"
      class="fixed inset-0 z-[9600] flex items-center justify-center pointer-events-none"
    >
      <div
        class="pointer-events-auto select-none w-[340px] rounded-xl border border-sky-400/80 bg-[#081526]/95 shadow-[0_12px_40px_rgba(0,0,0,0.8)] p-4 text-sky-50"
      >
        <div class="flex items-center justify-between gap-2 pb-2 border-b border-sky-400/25">
          <div class="flex items-center gap-2">
            <span class="inline-block w-2.5 h-2.5 rounded-full bg-sky-400 shadow-[0_0_8px_#38bdf8]" />
            <span class="text-[14px] font-bold tracking-wide text-sky-300">Zona de Pesca</span>
          </div>
          <span class="px-2 py-0.5 rounded text-[11px] font-mono bg-sky-500/20 border border-sky-400/40 text-sky-200">
            {{ fishingAlert.map }} · {{ fishingAlert.hitWater ? 'Agua' : 'Orilla' }}
          </span>
        </div>

        <div class="py-3 space-y-1.5 text-[13px]">
          <div class="font-semibold text-white">{{ fishingAlert.spotName }}</div>
          <div class="text-[12px] text-sky-200/80 font-mono">
            Click: ({{ fishingAlert.clickX }}, {{ fishingAlert.clickY }})
            <span v-if="fishingAlert.waterZ !== undefined"> · Z={{ fishingAlert.waterZ }}</span>
          </div>
        </div>

        <div class="flex justify-end pt-2 border-t border-sky-400/20">
          <button
            type="button"
            class="px-3.5 py-1.5 rounded-md text-[12px] font-semibold bg-sky-500/85 hover:bg-sky-400 text-slate-950 transition-colors cursor-pointer"
            @click="closeFishingAlert"
          >
            Cerrar
          </button>
        </div>
      </div>
    </div>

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
