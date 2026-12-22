<script setup lang="ts">
import { computed, onMounted, onUnmounted, ref } from 'vue'
import { xelion } from '../../core/bridge/xelion'
import GameItemIcon from '../../shared/components/GameItemIcon.vue'
import XelionBadge from '../../shared/components/XelionBadge.vue'
import XelionButton from '../../shared/components/XelionButton.vue'

interface PetEntry {
  petRegNum: number
  pupId: number
  pupIdx: string
  speciesName: string
  role: string
  name: string
  itemId: number
  isActive: boolean
  level: number
  maxLevel: number
  exp: number
  nextExp: number
  hp: number
  maxHp: number
  sp: number
  maxSp: number
  str: number
  end: number
  int: number
  dex: number
  spr: number
  minDmg: number
  maxDmg: number
  def: number
  mDef: number
  hitRate: number
  evasion: number
  critRate: number
  attackRange: number
  attackSpeedMs: number
  hpRegen: number
  spRegen: number
  mind: number
  mindLabel: string
  stress: number
  combatMode: number // 0=Pasivo, 1=Asistir, 2=Defensivo
}

interface PetActiveRuntime {
  handle: number
  aiActive: boolean
  pendingNewName: boolean
  masterCalling: boolean
  isMoving: boolean
  isRunning: boolean
  mindFrac: number
  stressFrac: number
  combatTargetHandle: number
  animationIndex: string
  summonedSeconds: number
  distToMaster: number
}

interface PetSyncPayload {
  pets: PetEntry[]
  activePetRegNum: number
  activeRuntime?: PetActiveRuntime
  cooldownRemainingSec: number
  maxLevel: number
  ownerLevel: number
  errorMsg?: string
}

const pets = ref<PetEntry[]>([])
const activePetRegNum = ref(0)
const activeRuntime = ref<PetActiveRuntime | null>(null)
const cooldownSec = ref(0)
const maxLevel = ref(150)
const ownerLevel = ref(1)
const errorMsg = ref('')
const hasReceived = ref(false)
const selectedRegNum = ref<number | null>(null)

const selectedPet = computed(() => {
  if (selectedRegNum.value === null) return null
  return pets.value.find((p) => p.petRegNum === selectedRegNum.value) ?? null
})

function pct(val: number, max: number): string {
  if (max <= 0) return '0%'
  return `${Math.max(0, Math.min(100, (val / max) * 100)).toFixed(1)}%`
}

function expPctLabel(p: PetEntry): string {
  if (p.nextExp <= 0) return 'MAX'
  return `${Math.max(0, Math.min(100, (p.exp / p.nextExp) * 100)).toFixed(1)}%`
}

function modeLabel(mode: number): string {
  if (mode === 0) return 'Pasivo'
  if (mode === 2) return 'Defensivo'
  return 'Asistir'
}

function modeTone(mode: number): 'blue' | 'green' | 'amber' {
  if (mode === 0) return 'blue'
  if (mode === 2) return 'amber'
  return 'green'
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

function mindTone(mind: number): string {
  if (mind >= 67) return 'bg-emerald-500'
  if (mind >= 34) return 'bg-amber-400'
  return 'bg-rose-500'
}

function refresh() {
  xelion.send('pet:requestSync', {})
}

function summonPet(pet: PetEntry) {
  if (pet.isActive) {
    xelion.send('pet:unsummon', { action: 'unsummon' })
  } else {
    xelion.send('pet:summon', { action: 'summon', petRegNum: pet.petRegNum })
  }
}

function setMode(pet: PetEntry, mode: number) {
  xelion.send('pet:setMode', { action: 'setMode', petRegNum: pet.petRegNum, mode })
}

function openDetail(pet: PetEntry) {
  selectedRegNum.value = pet.petRegNum
}

function backToList() {
  selectedRegNum.value = null
}

let offSync: (() => void) | null = null

onMounted(() => {
  offSync = xelion.on<PetSyncPayload>('pet:sync', (payload) => {
    hasReceived.value = true
    pets.value = Array.isArray(payload?.pets) ? payload.pets : []
    activePetRegNum.value = payload?.activePetRegNum ?? 0
    activeRuntime.value = payload?.activeRuntime ?? null
    cooldownSec.value = payload?.cooldownRemainingSec ?? 0
    maxLevel.value = payload?.maxLevel ?? 150
    ownerLevel.value = payload?.ownerLevel ?? 1
    errorMsg.value = payload?.errorMsg ?? ''
  })
  refresh()
})

onUnmounted(() => {
  offSync?.()
})
</script>

<template>
  <div class="space-y-3 text-xs text-slate-200 select-none">
    <!-- Error banner -->
    <div
      v-if="errorMsg"
      class="px-2.5 py-1.5 rounded border border-rose-500/60 bg-rose-950/60 text-rose-200 text-[11px]"
    >
      {{ errorMsg }}
    </div>

    <!-- ===================== VISTA 2: DETALLE DE MASCOTA ===================== -->
    <template v-if="selectedPet">
      <div class="flex items-center justify-between gap-2">
        <XelionButton variant="secondary" @click="backToList">← Volver al listado</XelionButton>
        <div class="text-[10px] text-slate-400 tabular-nums">
          Tope dueño: Lv.{{ ownerLevel }} · Máx: Lv.{{ maxLevel }}
        </div>
      </div>

      <!-- Cabecera -->
      <div class="flex items-center gap-3 p-2.5 rounded border border-amber-400/40 bg-slate-900/85">
        <div class="shrink-0 flex items-center justify-center w-11 h-11 rounded bg-slate-800/90 border border-slate-700">
          <GameItemIcon :item-id="selectedPet.itemId" :size="34" />
        </div>
        <div class="min-w-0 flex-1">
          <div class="flex items-center gap-2">
            <span class="text-sm font-bold text-amber-200 truncate">{{ selectedPet.name }}</span>
            <XelionBadge :tone="selectedPet.isActive ? 'green' : 'blue'">
              {{ selectedPet.isActive ? 'Invocada' : 'Guardada' }}
            </XelionBadge>
          </div>
          <div class="text-[11px] text-slate-400 truncate">
            {{ selectedPet.speciesName }} · {{ selectedPet.role }} · Lv.{{ selectedPet.level }}
          </div>
          <div class="flex flex-wrap gap-x-3 text-[10px] text-slate-400 mt-0.5 tabular-nums">
            <span>Reg #{{ selectedPet.petRegNum }}</span>
            <span v-if="selectedPet.isActive && activeRuntime">
              Handle {{ hexHandle(activeRuntime.handle) }} · {{ formatDuration(activeRuntime.summonedSeconds) }}
            </span>
          </div>
        </div>
        <XelionButton
          :variant="selectedPet.isActive ? 'secondary' : 'primary'"
          :disabled="!selectedPet.isActive && cooldownSec > 0"
          @click="summonPet(selectedPet)"
        >
          {{
            selectedPet.isActive
              ? 'Guardar'
              : cooldownSec > 0
                ? `${cooldownSec}s`
                : 'Invocar'
          }}
        </XelionButton>
      </div>

      <!-- Barras HP / SP / EXP / Mind / Stress -->
      <div class="space-y-2 p-2.5 rounded border border-slate-700/80 bg-slate-900/75">
        <!-- EXP -->
        <div>
          <div class="flex justify-between text-[11px] mb-0.5">
            <span class="text-amber-300 font-semibold">EXP (Lv.{{ selectedPet.level }})</span>
            <span class="tabular-nums text-slate-200">
              {{ selectedPet.exp }} / {{ selectedPet.nextExp || 'MAX' }} ({{ expPctLabel(selectedPet) }})
            </span>
          </div>
          <div class="h-2 rounded bg-slate-800 overflow-hidden border border-slate-700/60">
            <div
              class="h-full bg-amber-400 transition-all duration-150"
              :style="{ width: selectedPet.nextExp > 0 ? pct(selectedPet.exp, selectedPet.nextExp) : '100%' }"
            />
          </div>
        </div>

        <div class="grid grid-cols-2 gap-2">
          <!-- HP -->
          <div>
            <div class="flex justify-between text-[11px] mb-0.5">
              <span class="text-rose-300 font-semibold">HP</span>
              <span class="tabular-nums text-slate-200">{{ selectedPet.hp }} / {{ selectedPet.maxHp }}</span>
            </div>
            <div class="h-2 rounded bg-slate-800 overflow-hidden border border-slate-700/60">
              <div class="h-full bg-rose-500 transition-all duration-150" :style="{ width: pct(selectedPet.hp, selectedPet.maxHp) }" />
            </div>
          </div>

          <!-- SP -->
          <div>
            <div class="flex justify-between text-[11px] mb-0.5">
              <span class="text-sky-300 font-semibold">SP</span>
              <span class="tabular-nums text-slate-200">{{ selectedPet.sp }} / {{ selectedPet.maxSp }}</span>
            </div>
            <div class="h-2 rounded bg-slate-800 overflow-hidden border border-slate-700/60">
              <div class="h-full bg-sky-500 transition-all duration-150" :style="{ width: pct(selectedPet.sp, selectedPet.maxSp) }" />
            </div>
          </div>

          <!-- Mind -->
          <div>
            <div class="flex justify-between text-[11px] mb-0.5">
              <span class="text-emerald-300 font-semibold">Ánimo · {{ selectedPet.mindLabel }}</span>
              <span class="tabular-nums text-slate-200">{{ selectedPet.mind }} / 100</span>
            </div>
            <div class="h-2 rounded bg-slate-800 overflow-hidden border border-slate-700/60">
              <div class="h-full transition-all duration-150" :class="mindTone(selectedPet.mind)" :style="{ width: pct(selectedPet.mind, 100) }" />
            </div>
          </div>

          <!-- Stress -->
          <div>
            <div class="flex justify-between text-[11px] mb-0.5">
              <span class="text-orange-300 font-semibold">Estrés</span>
              <span class="tabular-nums text-slate-200">{{ selectedPet.stress }} / 10</span>
            </div>
            <div class="h-2 rounded bg-slate-800 overflow-hidden border border-slate-700/60">
              <div class="h-full bg-orange-500 transition-all duration-150" :style="{ width: pct(selectedPet.stress, 10) }" />
            </div>
          </div>
        </div>
      </div>

      <!-- Stats de Combate -->
      <div class="p-2.5 rounded border border-slate-700/80 bg-slate-900/75 space-y-2">
        <div class="text-[10px] font-bold uppercase tracking-wider text-amber-300/90">
          Atributos &amp; Combate
        </div>
        <div class="grid grid-cols-5 gap-1.5 text-[11px] text-center">
          <div class="py-1 px-1 rounded bg-slate-800/80 border border-slate-700/60">
            <div class="text-[9px] text-slate-400">STR</div>
            <div class="font-bold tabular-nums text-amber-200">{{ selectedPet.str ?? 0 }}</div>
          </div>
          <div class="py-1 px-1 rounded bg-slate-800/80 border border-slate-700/60">
            <div class="text-[9px] text-slate-400">END</div>
            <div class="font-bold tabular-nums text-emerald-200">{{ selectedPet.end ?? 0 }}</div>
          </div>
          <div class="py-1 px-1 rounded bg-slate-800/80 border border-slate-700/60">
            <div class="text-[9px] text-slate-400">INT</div>
            <div class="font-bold tabular-nums text-sky-200">{{ selectedPet.int ?? 0 }}</div>
          </div>
          <div class="py-1 px-1 rounded bg-slate-800/80 border border-slate-700/60">
            <div class="text-[9px] text-slate-400">DEX</div>
            <div class="font-bold tabular-nums text-lime-200">{{ selectedPet.dex ?? 0 }}</div>
          </div>
          <div class="py-1 px-1 rounded bg-slate-800/80 border border-slate-700/60">
            <div class="text-[9px] text-slate-400">SPR</div>
            <div class="font-bold tabular-nums text-violet-200">{{ selectedPet.spr ?? 0 }}</div>
          </div>
        </div>
        <div class="grid grid-cols-3 gap-2 text-[11px]">
          <div class="p-1.5 rounded bg-slate-800/70 border border-slate-700/50">
            <div class="text-[10px] text-slate-400">Ataque</div>
            <div class="font-semibold tabular-nums text-slate-100">
              {{ selectedPet.minDmg }} ~ {{ selectedPet.maxDmg }}
            </div>
          </div>
          <div class="p-1.5 rounded bg-slate-800/70 border border-slate-700/50">
            <div class="text-[10px] text-slate-400">Defensa / Def. Mág.</div>
            <div class="font-semibold tabular-nums text-slate-100">
              {{ selectedPet.def }} / {{ selectedPet.mDef }}
            </div>
          </div>
          <div class="p-1.5 rounded bg-slate-800/70 border border-slate-700/50">
            <div class="text-[10px] text-slate-400">Crítico</div>
            <div class="font-semibold tabular-nums text-amber-300">{{ selectedPet.critRate.toFixed(1) }}%</div>
          </div>
          <div class="p-1.5 rounded bg-slate-800/70 border border-slate-700/50">
            <div class="text-[10px] text-slate-400">Precisión / Evasión</div>
            <div class="font-semibold tabular-nums text-slate-100">
              {{ selectedPet.hitRate }} / {{ selectedPet.evasion }}
            </div>
          </div>
          <div class="p-1.5 rounded bg-slate-800/70 border border-slate-700/50">
            <div class="text-[10px] text-slate-400">Vel. de Ataque</div>
            <div class="font-semibold tabular-nums text-slate-100">
              {{ (selectedPet.attackSpeedMs / 1000).toFixed(2) }}s
            </div>
          </div>
          <div class="p-1.5 rounded bg-slate-800/70 border border-slate-700/50">
            <div class="text-[10px] text-slate-400">Rango / Regen</div>
            <div class="font-semibold tabular-nums text-slate-100">
              {{ selectedPet.attackRange }}u · +{{ selectedPet.hpRegen }}hp
            </div>
          </div>
        </div>
      </div>

      <!-- Selector de Modo de Combate -->
      <div class="p-2.5 rounded border border-slate-700/80 bg-slate-900/75 space-y-2">
        <div class="flex items-center justify-between">
          <span class="text-[10px] font-bold uppercase tracking-wider text-amber-300/90">
            Modo de Combate
          </span>
          <XelionBadge :tone="modeTone(selectedPet.combatMode)">
            {{ modeLabel(selectedPet.combatMode) }}
          </XelionBadge>
        </div>
        <div class="grid grid-cols-3 gap-1.5">
          <button
            v-for="opt in [
              { id: 0, label: 'Pasivo', desc: 'Solo sigue' },
              { id: 1, label: 'Asistir', desc: 'Ataca tu objetivo' },
              { id: 2, label: 'Defensivo', desc: 'Te defiende' },
            ]"
            :key="opt.id"
            type="button"
            class="px-2 py-1.5 rounded border text-center transition-colors"
            :class="
              selectedPet.combatMode === opt.id
                ? 'border-amber-400 bg-amber-500/20 text-amber-200'
                : 'border-slate-700 bg-slate-800/70 text-slate-300 hover:border-slate-500'
            "
            @click="setMode(selectedPet, opt.id)"
          >
            <div class="font-semibold text-[11px]">{{ opt.label }}</div>
            <div class="text-[9px] text-slate-400">{{ opt.desc }}</div>
          </button>
        </div>
      </div>

      <!-- Estado de IA en vivo (solo si está invocada) -->
      <div
        v-if="selectedPet.isActive && activeRuntime"
        class="p-2.5 rounded border border-slate-700/80 bg-slate-900/75 space-y-1.5"
      >
        <div class="text-[10px] font-bold uppercase tracking-wider text-amber-300/90">
          Estado en Vivo
        </div>
        <div class="flex flex-wrap gap-1.5">
          <XelionBadge :tone="activeRuntime.aiActive ? 'green' : 'red'">
            IA: {{ activeRuntime.aiActive ? 'Activa' : 'Inactiva' }}
          </XelionBadge>
          <XelionBadge :tone="activeRuntime.isRunning ? 'green' : activeRuntime.isMoving ? 'amber' : 'blue'">
            {{ activeRuntime.isRunning ? 'Corriendo' : activeRuntime.isMoving ? 'Caminando' : 'Quieta' }}
          </XelionBadge>
          <XelionBadge :tone="activeRuntime.masterCalling ? 'green' : 'blue'">
            Llamada: {{ activeRuntime.masterCalling ? 'Sí' : 'No' }}
          </XelionBadge>
          <XelionBadge :tone="activeRuntime.combatTargetHandle ? 'amber' : 'blue'">
            Target: {{ activeRuntime.combatTargetHandle ? hexHandle(activeRuntime.combatTargetHandle) : 'Ninguno' }}
          </XelionBadge>
        </div>
        <div class="text-[10px] text-slate-400 tabular-nums pt-0.5">
          Dist. al dueño: {{ activeRuntime.distToMaster }}u · MindFrac: {{ activeRuntime.mindFrac }} · StressFrac: {{ activeRuntime.stressFrac }}
        </div>
      </div>
    </template>

    <!-- ===================== VISTA 1: LISTADO DE MASCOTAS ===================== -->
    <template v-else>
      <div class="flex items-center justify-between text-slate-300">
        <span>Mis Mascotas ({{ pets.length }})</span>
        <div class="flex items-center gap-2">
          <XelionBadge v-if="cooldownSec > 0" tone="amber">CD {{ cooldownSec }}s</XelionBadge>
          <XelionButton variant="secondary" @click="refresh">Actualizar</XelionButton>
        </div>
      </div>

      <div
        v-if="pets.length === 0"
        class="flex flex-col items-center justify-center gap-2 py-8 px-4 rounded border border-slate-700/70 bg-slate-900/70 text-center"
      >
        <div class="text-sm font-semibold text-slate-200">
          {{ hasReceived ? 'Todavía no tenés mascotas' : 'Cargando mascotas...' }}
        </div>
        <div class="text-[11px] text-slate-400 max-w-xs">
          Usá una cápsula de mascota (<span class="text-amber-300">P_Slime</span>,
          <span class="text-amber-300">P_Honeying</span> o
          <span class="text-amber-300">P_Kebing</span>) en tu inventario para registrarla acá.
        </div>
      </div>

      <div v-else class="space-y-2 max-h-[380px] overflow-y-auto pr-0.5">
        <div
          v-for="p in pets"
          :key="p.petRegNum"
          class="flex items-center gap-2.5 p-2 rounded border bg-slate-900/80 transition-colors"
          :class="p.isActive ? 'border-amber-400/70' : 'border-slate-700/80 hover:border-slate-600'"
        >
          <div class="shrink-0 flex items-center justify-center w-10 h-10 rounded bg-slate-800/90 border border-slate-700">
            <GameItemIcon :item-id="p.itemId" :size="30" />
          </div>

          <div class="min-w-0 flex-1">
            <div class="flex items-center gap-1.5">
              <span class="font-bold text-slate-100 truncate">{{ p.name }}</span>
              <span class="text-[10px] text-amber-300 font-semibold tabular-nums">Lv.{{ p.level }}</span>
              <XelionBadge v-if="p.isActive" tone="green">Activa</XelionBadge>
              <XelionBadge :tone="modeTone(p.combatMode)">{{ modeLabel(p.combatMode) }}</XelionBadge>
            </div>
            <div class="text-[10px] text-slate-400 truncate">
              {{ p.speciesName }} · {{ p.role }}
            </div>
            <div class="mt-1 flex items-center gap-2">
              <div class="flex-1 h-1.5 rounded bg-slate-800 overflow-hidden border border-slate-700/60">
                <div class="h-full bg-rose-500" :style="{ width: pct(p.hp, p.maxHp) }" />
              </div>
              <span class="text-[10px] tabular-nums text-slate-300 shrink-0">{{ p.hp }}/{{ p.maxHp }}</span>
            </div>
          </div>

          <div class="flex flex-col gap-1 shrink-0">
            <XelionButton
              :variant="p.isActive ? 'secondary' : 'primary'"
              :disabled="!p.isActive && cooldownSec > 0"
              @click="summonPet(p)"
            >
              {{ p.isActive ? 'Guardar' : cooldownSec > 0 ? `${cooldownSec}s` : 'Invocar' }}
            </XelionButton>
            <XelionButton variant="secondary" @click="openDetail(p)">Detalles</XelionButton>
          </div>
        </div>
      </div>
    </template>
  </div>
</template>
