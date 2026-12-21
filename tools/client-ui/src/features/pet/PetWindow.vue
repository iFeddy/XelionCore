<script setup lang="ts">
import { computed, onMounted, onUnmounted, ref } from 'vue'
import { xelion } from '../../core/bridge/xelion'
import GameItemIcon from '../../shared/components/GameItemIcon.vue'
import XelionBadge from '../../shared/components/XelionBadge.vue'
import XelionButton from '../../shared/components/XelionButton.vue'

interface PetDetailState {
  handle: number
  petRegNum: number
  pupId: number
  pupIdx: string
  speciesName: string
  name: string
  itemId: number
  itemSlot: number
  hp: number
  maxHp: number
  sp: number
  maxSp: number
  mind: number
  mindLabel: string
  mindFrac: number
  stress: number
  stressFrac: number
  mapId: string
  x: number
  y: number
  dir: number
  dirDeg: number
  targetX: number
  targetY: number
  isMoving: boolean
  isRunning: boolean
  moveSpeed: number
  baseSpeed: number
  distToMaster: number
  aiActive: boolean
  pendingNewName: boolean
  masterCalling: boolean
  followTargetHandle: number
  followGap: number
  followStop: number
  animationIndex: string
  summonedSeconds: number
}

interface PetSyncPayload {
  summoned: boolean
  pet?: PetDetailState
}

const summoned = ref(false)
const pet = ref<PetDetailState | null>(null)
const hasReceived = ref(false)

function pct(val: number, max: number): string {
  if (max <= 0) return '0%'
  return `${Math.max(0, Math.min(100, (val / max) * 100)).toFixed(1)}%`
}

function formatDuration(sec: number): string {
  const s = Math.max(0, Math.floor(sec))
  const m = Math.floor(s / 60)
  const r = s % 60
  return `${String(m).padStart(2, '0')}:${String(r).padStart(2, '0')}`
}

function hexHandle(h: number): string {
  if (!h) return '0x0000'
  return `0x${h.toString(16).toUpperCase().padStart(4, '0')}`
}

const moveBadge = computed(() => {
  if (!pet.value) return { label: '—', tone: 'slate' as const }
  if (pet.value.isRunning) return { label: 'Corriendo', tone: 'green' as const }
  if (pet.value.isMoving) return { label: 'Caminando', tone: 'amber' as const }
  return { label: 'Quieta', tone: 'blue' as const }
})

const mindTone = computed(() => {
  const m = pet.value?.mind ?? 0
  if (m >= 67) return 'bg-emerald-500'
  if (m >= 34) return 'bg-amber-400'
  return 'bg-rose-500'
})

function refresh() {
  xelion.send('pet:requestSync', {})
}

let offSync: (() => void) | null = null

onMounted(() => {
  offSync = xelion.on<PetSyncPayload>('pet:sync', (payload) => {
    hasReceived.value = true
    summoned.value = Boolean(payload?.summoned && payload?.pet)
    pet.value = payload?.pet ?? null
  })
  refresh()
})

onUnmounted(() => {
  offSync?.()
})
</script>

<template>
  <div class="space-y-3 text-xs text-slate-200 select-none">
    <!-- Empty / Not summoned -->
    <div
      v-if="!summoned || !pet"
      class="flex flex-col items-center justify-center gap-3 py-8 px-4 rounded border border-slate-700/70 bg-slate-900/70 text-center"
    >
      <div class="text-sm font-semibold text-slate-200">
        {{ hasReceived ? 'No hay mascota invocada' : 'Consultando estado...' }}
      </div>
      <div class="text-[11px] text-slate-400 max-w-xs">
        Usá un ítem de mascota (<span class="text-amber-300">P_Slime</span>,
        <span class="text-amber-300">P_Honeying</span> o
        <span class="text-amber-300">P_Kebing</span>) en tu inventario para ver sus datos en vivo.
      </div>
      <XelionButton variant="secondary" @click="refresh">Actualizar</XelionButton>
    </div>

    <!-- Summoned pet full live panel -->
    <template v-else>
      <!-- Header -->
      <div class="flex items-center gap-3 p-2.5 rounded border border-amber-400/40 bg-slate-900/85">
        <div class="shrink-0 flex items-center justify-center w-11 h-11 rounded bg-slate-800/90 border border-slate-700">
          <GameItemIcon :item-id="pet.itemId" :size="34" />
        </div>
        <div class="min-w-0 flex-1">
          <div class="flex items-center gap-2">
            <span class="text-sm font-bold text-amber-200 truncate">{{ pet.name }}</span>
            <XelionBadge :tone="moveBadge.tone">{{ moveBadge.label }}</XelionBadge>
          </div>
          <div class="text-[11px] text-slate-400 truncate">
            {{ pet.speciesName }} ({{ pet.pupIdx }} · PupID {{ pet.pupId }})
          </div>
          <div class="flex flex-wrap gap-x-3 gap-y-0.5 text-[10px] text-slate-400 mt-0.5">
            <span>Reg #{{ pet.petRegNum }}</span>
            <span>Handle {{ hexHandle(pet.handle) }} ({{ pet.handle }})</span>
            <span>Item {{ pet.itemId }} · Slot {{ pet.itemSlot }}</span>
            <span>Tiempo {{ formatDuration(pet.summonedSeconds) }}</span>
          </div>
        </div>
        <XelionButton variant="secondary" @click="refresh">Refrescar</XelionButton>
      </div>

      <!-- Vitals & Tendency bars -->
      <div class="grid grid-cols-2 gap-2 p-2.5 rounded border border-slate-700/80 bg-slate-900/75">
        <!-- HP -->
        <div>
          <div class="flex justify-between text-[11px] mb-0.5">
            <span class="text-rose-300 font-semibold">HP</span>
            <span class="tabular-nums text-slate-200">{{ pet.hp }} / {{ pet.maxHp }}</span>
          </div>
          <div class="h-2 rounded bg-slate-800 overflow-hidden border border-slate-700/60">
            <div class="h-full bg-rose-500 transition-all duration-150" :style="{ width: pct(pet.hp, pet.maxHp) }" />
          </div>
        </div>

        <!-- SP -->
        <div>
          <div class="flex justify-between text-[11px] mb-0.5">
            <span class="text-sky-300 font-semibold">SP</span>
            <span class="tabular-nums text-slate-200">{{ pet.sp }} / {{ pet.maxSp }}</span>
          </div>
          <div class="h-2 rounded bg-slate-800 overflow-hidden border border-slate-700/60">
            <div class="h-full bg-sky-500 transition-all duration-150" :style="{ width: pct(pet.sp, pet.maxSp) }" />
          </div>
        </div>

        <!-- Mind -->
        <div>
          <div class="flex justify-between text-[11px] mb-0.5">
            <span class="text-emerald-300 font-semibold">Ánimo (Mind) · {{ pet.mindLabel }}</span>
            <span class="tabular-nums text-slate-200">{{ pet.mind }} / 100</span>
          </div>
          <div class="h-2 rounded bg-slate-800 overflow-hidden border border-slate-700/60">
            <div class="h-full transition-all duration-150" :class="mindTone" :style="{ width: pct(pet.mind, 100) }" />
          </div>
          <div class="text-[10px] text-slate-500 mt-0.5 tabular-nums">Frac: {{ pet.mindFrac }}</div>
        </div>

        <!-- Stress -->
        <div>
          <div class="flex justify-between text-[11px] mb-0.5">
            <span class="text-orange-300 font-semibold">Estrés (Stress)</span>
            <span class="tabular-nums text-slate-200">{{ pet.stress }} / 10</span>
          </div>
          <div class="h-2 rounded bg-slate-800 overflow-hidden border border-slate-700/60">
            <div class="h-full bg-orange-500 transition-all duration-150" :style="{ width: pct(pet.stress, 10) }" />
          </div>
          <div class="text-[10px] text-slate-500 mt-0.5 tabular-nums">Frac: {{ pet.stressFrac }}</div>
        </div>
      </div>

      <!-- Spatial / Movement -->
      <div class="p-2.5 rounded border border-slate-700/80 bg-slate-900/75 space-y-1.5">
        <div class="text-[10px] font-bold uppercase tracking-wider text-amber-300/90">
          Ubicación y Movimiento
        </div>
        <div class="grid grid-cols-3 gap-2 text-[11px]">
          <div class="p-1.5 rounded bg-slate-800/70 border border-slate-700/50">
            <div class="text-[10px] text-slate-400">Mapa</div>
            <div class="font-semibold text-slate-100">{{ pet.mapId || '—' }}</div>
          </div>
          <div class="p-1.5 rounded bg-slate-800/70 border border-slate-700/50">
            <div class="text-[10px] text-slate-400">Posición (X, Y)</div>
            <div class="font-semibold tabular-nums text-slate-100">{{ pet.x }}, {{ pet.y }}</div>
          </div>
          <div class="p-1.5 rounded bg-slate-800/70 border border-slate-700/50">
            <div class="text-[10px] text-slate-400">Destino (X, Y)</div>
            <div class="font-semibold tabular-nums text-slate-100">{{ pet.targetX }}, {{ pet.targetY }}</div>
          </div>
          <div class="p-1.5 rounded bg-slate-800/70 border border-slate-700/50">
            <div class="text-[10px] text-slate-400">Dirección</div>
            <div class="font-semibold tabular-nums text-slate-100">{{ pet.dirDeg }}° ({{ pet.dir }})</div>
          </div>
          <div class="p-1.5 rounded bg-slate-800/70 border border-slate-700/50">
            <div class="text-[10px] text-slate-400">Velocidad</div>
            <div class="font-semibold tabular-nums text-slate-100">{{ pet.moveSpeed }} / {{ pet.baseSpeed }}</div>
          </div>
          <div class="p-1.5 rounded bg-slate-800/70 border border-slate-700/50">
            <div class="text-[10px] text-slate-400">Dist. al dueño</div>
            <div class="font-semibold tabular-nums text-slate-100">{{ pet.distToMaster }} u</div>
          </div>
        </div>
      </div>

      <!-- AI / Lua -->
      <div class="p-2.5 rounded border border-slate-700/80 bg-slate-900/75 space-y-1.5">
        <div class="text-[10px] font-bold uppercase tracking-wider text-amber-300/90">
          Estado de IA (PetBase.lua)
        </div>
        <div class="flex flex-wrap gap-1.5">
          <XelionBadge :tone="pet.aiActive ? 'green' : 'red'">
            IA: {{ pet.aiActive ? 'Activa' : 'Inactiva' }}
          </XelionBadge>
          <XelionBadge :tone="pet.pendingNewName ? 'amber' : 'blue'">
            Nombre pend.: {{ pet.pendingNewName ? 'Sí' : 'No' }}
          </XelionBadge>
          <XelionBadge :tone="pet.masterCalling ? 'green' : 'blue'">
            Llamada: {{ pet.masterCalling ? 'Sí' : 'No' }}
          </XelionBadge>
        </div>
        <div class="grid grid-cols-2 gap-2 text-[11px] pt-1">
          <div class="p-1.5 rounded bg-slate-800/70 border border-slate-700/50">
            <div class="text-[10px] text-slate-400">Follow Target</div>
            <div class="font-semibold tabular-nums text-slate-100">
              {{ pet.followTargetHandle ? `${hexHandle(pet.followTargetHandle)} (${pet.followTargetHandle})` : 'Ninguno' }}
            </div>
            <div class="text-[10px] text-slate-400 tabular-nums">
              Gap: {{ pet.followGap }} · Stop: {{ pet.followStop }}
            </div>
          </div>
          <div class="p-1.5 rounded bg-slate-800/70 border border-slate-700/50">
            <div class="text-[10px] text-slate-400">Animación</div>
            <div class="font-semibold text-slate-100 truncate">{{ pet.animationIndex || 'default' }}</div>
          </div>
        </div>
      </div>
    </template>
  </div>
</template>
