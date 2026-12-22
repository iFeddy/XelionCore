<script setup lang="ts">
import { computed, onMounted, onUnmounted, ref } from 'vue'
import {
  ArrowLeft,
  Clock,
  Compass,
  Crosshair,
  Flame,
  Heart,
  PackageCheck,
  PauseCircle,
  PawPrint,
  Shield,
  ShieldCheck,
  Smile,
  Sparkles,
  Star,
  Swords,
  Timer,
  Zap,
} from 'lucide-vue-next'
import { xelion } from '../../core/bridge/xelion'
import GameItemIcon from '../../shared/components/GameItemIcon.vue'
import XelionBadge from '../../shared/components/XelionBadge.vue'
import XelionButton from '../../shared/components/XelionButton.vue'
import { getGameMobByInx } from '../../shared/gameAssets'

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
const brokenPortraits = ref<Record<number, boolean>>({})

const combatModes = [
  { id: 0, label: 'Pasivo', desc: 'Solo sigue', icon: PauseCircle },
  { id: 1, label: 'Asistir', desc: 'Ataca tu objetivo', icon: Swords },
  { id: 2, label: 'Defensivo', desc: 'Te defiende', icon: ShieldCheck },
] as const

const customPetArtModules = import.meta.glob<string>(
  '../../assets/pets/*.{jpg,jpeg,png,webp}',
  { eager: true, import: 'default' },
)

const customPetArtByIdx: Record<string, string> = {}
for (const [path, url] of Object.entries(customPetArtModules)) {
  const file = path.split('/').pop() || ''
  const key = file.replace(/\.[^.]+$/, '').toLowerCase()
  if (key && url) customPetArtByIdx[key] = url
}

function petCardArtUrl(pet: PetEntry): string {
  const key = pet.pupIdx?.trim().toLowerCase()
  if (key && customPetArtByIdx[key]) return customPetArtByIdx[key]
  return ''
}

function petPortraitUrl(pet: PetEntry): string {
  if (brokenPortraits.value[pet.petRegNum]) return ''
  const custom = petCardArtUrl(pet)
  if (custom) return custom
  const rawIdx = pet.pupIdx?.trim()
  if (!rawIdx) return ''
  const direct = getGameMobByInx(rawIdx)?.iconUrl
  if (direct) return direct
  const stripped = rawIdx.replace(/^P_/i, '')
  if (stripped && stripped !== rawIdx) {
    return getGameMobByInx(stripped)?.iconUrl || ''
  }
  return ''
}

function markPortraitBroken(regNum: number) {
  brokenPortraits.value = { ...brokenPortraits.value, [regNum]: true }
}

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

function modeInitial(mode: number): string {
  if (mode === 0) return 'P'
  if (mode === 2) return 'D'
  return 'A'
}

function modeBadgeClass(mode: number): string {
  if (mode === 0) return 'border-sky-400/60 text-sky-300'
  if (mode === 2) return 'border-[#c7a14a]/80 text-[#ffe45e]'
  return 'border-emerald-400/60 text-emerald-300'
}

function modeTone(mode: number): 'blue' | 'green' | 'gold' {
  if (mode === 0) return 'blue'
  if (mode === 2) return 'gold'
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
  xelion.send('pet:requestSync', {})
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
        <XelionButton variant="secondary" @click="backToList">
          <span class="inline-flex items-center gap-1.5">
            <ArrowLeft :size="13" />
            <span>Volver al listado</span>
          </span>
        </XelionButton>
        <div class="text-[10px] text-slate-400 tabular-nums">
          Tope dueño: Lv.{{ ownerLevel }} · Máx: Lv.{{ maxLevel }}
        </div>
      </div>

      <!-- Cabecera -->
      <div class="flex items-center gap-3 p-2.5 rounded-lg border border-[#c7a14a]/60 bg-gradient-to-b from-[#222427] via-[#18191c] to-[#111214]">
        <div class="shrink-0 flex items-center justify-center w-12 h-12 rounded-lg bg-[#141518] border border-white/10 overflow-hidden">
          <img
            v-if="petPortraitUrl(selectedPet)"
            :src="petPortraitUrl(selectedPet)"
            :alt="selectedPet.name"
            class="select-none pointer-events-none"
            :class="petCardArtUrl(selectedPet) ? 'w-full h-full object-cover' : 'w-10 h-10 object-contain'"
            draggable="false"
            @error="markPortraitBroken(selectedPet.petRegNum)"
          />
          <GameItemIcon
            v-else
            :item-id="selectedPet.itemId"
            :item-inx="selectedPet.pupIdx"
            :size="34"
          >
            <template #fallback>
              <PawPrint :size="24" class="text-amber-300/80" />
            </template>
          </GameItemIcon>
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
          <div
            v-if="selectedPet.isActive && activeRuntime"
            class="flex flex-wrap items-center gap-x-3 text-[10px] text-slate-400 mt-0.5 tabular-nums"
          >
            <span class="inline-flex items-center gap-1">
              <Clock :size="11" class="text-slate-400" />
              {{ formatDuration(activeRuntime.summonedSeconds) }}
            </span>
            <span class="inline-flex items-center gap-1">
              <Compass :size="11" class="text-slate-400" />
              {{ activeRuntime.distToMaster }}u
            </span>
          </div>
        </div>
        <XelionButton
          :variant="selectedPet.isActive ? 'secondary' : 'primary'"
          :disabled="!selectedPet.isActive && cooldownSec > 0"
          @click="summonPet(selectedPet)"
        >
          <span class="inline-flex items-center gap-1.5">
            <PackageCheck v-if="selectedPet.isActive" :size="13" />
            <Clock v-else-if="cooldownSec > 0" :size="13" />
            <Sparkles v-else :size="13" />
            <span>
              {{
                selectedPet.isActive
                  ? 'Guardar'
                  : cooldownSec > 0
                    ? `${cooldownSec}s`
                    : 'Invocar'
              }}
            </span>
          </span>
        </XelionButton>
      </div>

      <!-- Barras HP / SP / EXP / Mind / Stress -->
      <div class="space-y-2 p-2.5 rounded-lg border border-white/35 bg-gradient-to-b from-[#222427] via-[#18191c] to-[#111214]">
        <!-- EXP -->
        <div>
          <div class="flex justify-between text-[11px] mb-0.5">
            <span class="inline-flex items-center gap-1 text-amber-300 font-semibold">
              <Star :size="12" />
              <span>EXP (Lv.{{ selectedPet.level }})</span>
            </span>
            <span class="tabular-nums text-slate-200">
              {{ selectedPet.exp }} / {{ selectedPet.nextExp || 'MAX' }} ({{ expPctLabel(selectedPet) }})
            </span>
          </div>
          <div class="h-2 rounded bg-[#111214] overflow-hidden border border-white/10">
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
              <span class="inline-flex items-center gap-1 text-rose-300 font-semibold">
                <Heart :size="12" />
                <span>HP</span>
              </span>
              <span class="tabular-nums text-slate-200">{{ selectedPet.hp }} / {{ selectedPet.maxHp }}</span>
            </div>
            <div class="h-2 rounded bg-[#111214] overflow-hidden border border-white/10">
              <div class="h-full bg-rose-500 transition-all duration-150" :style="{ width: pct(selectedPet.hp, selectedPet.maxHp) }" />
            </div>
          </div>

          <!-- SP -->
          <div>
            <div class="flex justify-between text-[11px] mb-0.5">
              <span class="inline-flex items-center gap-1 text-sky-300 font-semibold">
                <Zap :size="12" />
                <span>SP</span>
              </span>
              <span class="tabular-nums text-slate-200">{{ selectedPet.sp }} / {{ selectedPet.maxSp }}</span>
            </div>
            <div class="h-2 rounded bg-[#111214] overflow-hidden border border-white/10">
              <div class="h-full bg-sky-500 transition-all duration-150" :style="{ width: pct(selectedPet.sp, selectedPet.maxSp) }" />
            </div>
          </div>

          <!-- Mind -->
          <div>
            <div class="flex justify-between text-[11px] mb-0.5">
              <span class="inline-flex items-center gap-1 text-emerald-300 font-semibold">
                <Smile :size="12" />
                <span>Ánimo · {{ selectedPet.mindLabel }}</span>
              </span>
              <span class="tabular-nums text-slate-200">{{ selectedPet.mind }} / 100</span>
            </div>
            <div class="h-2 rounded bg-[#111214] overflow-hidden border border-white/10">
              <div class="h-full transition-all duration-150" :class="mindTone(selectedPet.mind)" :style="{ width: pct(selectedPet.mind, 100) }" />
            </div>
          </div>

          <!-- Stress -->
          <div>
            <div class="flex justify-between text-[11px] mb-0.5">
              <span class="inline-flex items-center gap-1 text-orange-300 font-semibold">
                <Flame :size="12" />
                <span>Estrés</span>
              </span>
              <span class="tabular-nums text-slate-200">{{ selectedPet.stress }} / 10</span>
            </div>
            <div class="h-2 rounded bg-[#111214] overflow-hidden border border-white/10">
              <div class="h-full bg-orange-500 transition-all duration-150" :style="{ width: pct(selectedPet.stress, 10) }" />
            </div>
          </div>
        </div>
      </div>

      <!-- Stats de Combate -->
      <div class="p-2.5 rounded-lg border border-white/35 bg-gradient-to-b from-[#222427] via-[#18191c] to-[#111214] space-y-2">
        <div class="flex items-center gap-1.5 text-[10px] font-bold uppercase tracking-wider text-[#ffe45e]">
          <Swords :size="12" />
          <span>Atributos &amp; Combate</span>
        </div>
        <div class="grid grid-cols-5 gap-1.5 text-[11px] text-center">
          <div class="py-1 px-1 rounded-md bg-[#141518] border border-white/30">
            <div class="text-[9px] text-slate-400">STR</div>
            <div class="font-bold tabular-nums text-amber-200">{{ selectedPet.str ?? 0 }}</div>
          </div>
          <div class="py-1 px-1 rounded-md bg-[#141518] border border-white/30">
            <div class="text-[9px] text-slate-400">END</div>
            <div class="font-bold tabular-nums text-emerald-200">{{ selectedPet.end ?? 0 }}</div>
          </div>
          <div class="py-1 px-1 rounded-md bg-[#141518] border border-white/30">
            <div class="text-[9px] text-slate-400">INT</div>
            <div class="font-bold tabular-nums text-sky-200">{{ selectedPet.int ?? 0 }}</div>
          </div>
          <div class="py-1 px-1 rounded-md bg-[#141518] border border-white/30">
            <div class="text-[9px] text-slate-400">DEX</div>
            <div class="font-bold tabular-nums text-lime-200">{{ selectedPet.dex ?? 0 }}</div>
          </div>
          <div class="py-1 px-1 rounded-md bg-[#141518] border border-white/30">
            <div class="text-[9px] text-slate-400">SPR</div>
            <div class="font-bold tabular-nums text-violet-200">{{ selectedPet.spr ?? 0 }}</div>
          </div>
        </div>
        <div class="grid grid-cols-3 gap-2 text-[11px]">
          <div class="p-1.5 rounded-md bg-[#141518] border border-white/30">
            <div class="flex items-center gap-1 text-[10px] text-slate-400">
              <Swords :size="11" class="text-rose-300/90" />
              <span>Ataque</span>
            </div>
            <div class="font-semibold tabular-nums text-slate-100">
              {{ selectedPet.minDmg }} ~ {{ selectedPet.maxDmg }}
            </div>
          </div>
          <div class="p-1.5 rounded-md bg-[#141518] border border-white/30">
            <div class="flex items-center gap-1 text-[10px] text-slate-400">
              <Shield :size="11" class="text-sky-300/90" />
              <span>Defensa / Mág.</span>
            </div>
            <div class="font-semibold tabular-nums text-slate-100">
              {{ selectedPet.def }} / {{ selectedPet.mDef }}
            </div>
          </div>
          <div class="p-1.5 rounded-md bg-[#141518] border border-white/30">
            <div class="flex items-center gap-1 text-[10px] text-slate-400">
              <Sparkles :size="11" class="text-amber-300/90" />
              <span>Crítico</span>
            </div>
            <div class="font-semibold tabular-nums text-amber-300">{{ selectedPet.critRate.toFixed(1) }}%</div>
          </div>
          <div class="p-1.5 rounded-md bg-[#141518] border border-white/30">
            <div class="flex items-center gap-1 text-[10px] text-slate-400">
              <Crosshair :size="11" class="text-lime-300/90" />
              <span>Prec. / Evasión</span>
            </div>
            <div class="font-semibold tabular-nums text-slate-100">
              {{ selectedPet.hitRate }} / {{ selectedPet.evasion }}
            </div>
          </div>
          <div class="p-1.5 rounded-md bg-[#141518] border border-white/30">
            <div class="flex items-center gap-1 text-[10px] text-slate-400">
              <Timer :size="11" class="text-cyan-300/90" />
              <span>Vel. Ataque</span>
            </div>
            <div class="font-semibold tabular-nums text-slate-100">
              {{ (selectedPet.attackSpeedMs / 1000).toFixed(2) }}s
            </div>
          </div>
          <div class="p-1.5 rounded-md bg-[#141518] border border-white/30">
            <div class="flex items-center gap-1 text-[10px] text-slate-400">
              <Compass :size="11" class="text-emerald-300/90" />
              <span>Rango / Regen</span>
            </div>
            <div class="font-semibold tabular-nums text-slate-100">
              {{ selectedPet.attackRange }}u · +{{ selectedPet.hpRegen }}hp
            </div>
          </div>
        </div>
      </div>

      <!-- Selector de Modo de Combate -->
      <div class="p-2.5 rounded-lg border border-white/35 bg-gradient-to-b from-[#222427] via-[#18191c] to-[#111214] space-y-2">
        <div class="flex items-center justify-between">
          <span class="inline-flex items-center gap-1.5 text-[10px] font-bold uppercase tracking-wider text-[#ffe45e]">
            <ShieldCheck :size="12" />
            <span>Modo de Combate</span>
          </span>
          <XelionBadge :tone="modeTone(selectedPet.combatMode)">
            {{ modeLabel(selectedPet.combatMode) }}
          </XelionBadge>
        </div>
        <div class="grid grid-cols-3 gap-1.5">
          <button
            v-for="opt in combatModes"
            :key="opt.id"
            type="button"
            class="px-2 py-1.5 rounded-lg border text-center transition-colors flex flex-col items-center gap-0.5"
            :class="
              selectedPet.combatMode === opt.id
                ? 'border-[#c7a14a] bg-gradient-to-b from-[#6e501b] via-[#473310] to-[#291d08] text-[#ffe45e]'
                : 'border-white/30 bg-[#141518] text-slate-300 hover:border-white/55'
            "
            @click="setMode(selectedPet, opt.id)"
          >
            <component :is="opt.icon" :size="14" />
            <div class="font-semibold text-[11px]">{{ opt.label }}</div>
            <div class="text-[9px] text-slate-400">{{ opt.desc }}</div>
          </button>
        </div>
      </div>

      <!-- Estado de IA en vivo (solo si está invocada) -->
      <div
        v-if="selectedPet.isActive && activeRuntime"
        class="p-2.5 rounded-lg border border-white/35 bg-gradient-to-b from-[#222427] via-[#18191c] to-[#111214] space-y-1.5"
      >
        <div class="text-[10px] font-bold uppercase tracking-wider text-[#ffe45e]">
          Estado en Vivo
        </div>
        <div class="flex flex-wrap gap-1.5">
          <XelionBadge :tone="activeRuntime.aiActive ? 'green' : 'slate'">
            IA: {{ activeRuntime.aiActive ? 'Activa' : 'Inactiva' }}
          </XelionBadge>
          <XelionBadge :tone="activeRuntime.isRunning ? 'green' : activeRuntime.isMoving ? 'gold' : 'blue'">
            {{ activeRuntime.isRunning ? 'Corriendo' : activeRuntime.isMoving ? 'Caminando' : 'Quieta' }}
          </XelionBadge>
          <XelionBadge :tone="activeRuntime.masterCalling ? 'green' : 'blue'">
            Llamada: {{ activeRuntime.masterCalling ? 'Sí' : 'No' }}
          </XelionBadge>
          <XelionBadge :tone="activeRuntime.combatTargetHandle ? 'gold' : 'blue'">
            Objetivo: {{ activeRuntime.combatTargetHandle ? hexHandle(activeRuntime.combatTargetHandle) : 'Ninguno' }}
          </XelionBadge>
        </div>
      </div>
    </template>

    <!-- ===================== VISTA 1: LISTADO DE MASCOTAS ===================== -->
    <template v-else>
      <div class="flex items-center justify-between gap-2 pb-0.5">
        <XelionBadge v-if="cooldownSec > 0" tone="gold">
          <span class="inline-flex items-center gap-1">
            <Clock :size="11" />
            <span>CD {{ cooldownSec }}s</span>
          </span>
        </XelionBadge>
        <div class="ml-auto text-right">
          <div class="inline-flex items-center justify-end gap-1.5 text-sm font-bold text-white leading-tight [text-shadow:0_1px_1px_#000]">
            <PawPrint :size="14" class="text-white/90 shrink-0" />
            <span>Mis Mascotas ({{ pets.length }})</span>
          </div>
        </div>
      </div>

      <div
        v-if="pets.length === 0"
        class="flex flex-col items-center justify-center gap-2 py-8 px-4 rounded-lg border border-white/35 bg-gradient-to-b from-[#222427] via-[#18191c] to-[#111214] text-center"
      >
        <div class="w-11 h-11 rounded-full bg-[#141518] border border-white/25 flex items-center justify-center">
          <PawPrint :size="22" class="text-white/80" />
        </div>
        <div class="text-sm font-semibold text-slate-200">
          {{ hasReceived ? 'Todavía no tenés mascotas' : 'Cargando mascotas...' }}
        </div>
        <div class="text-[11px] text-slate-400 max-w-xs">
          Usá una cápsula de mascota (<span class="text-amber-300">P_Slime</span>,
          <span class="text-amber-300">P_Honeying</span> o
          <span class="text-amber-300">P_Kebing</span>) en tu inventario para registrarla acá.
        </div>
      </div>

      <div v-else class="grid grid-cols-3 gap-2.5 max-h-[400px] overflow-y-auto pr-0.5">
        <div
          v-for="p in pets"
          :key="p.petRegNum"
          class="group rounded-lg border bg-gradient-to-b from-[#222427] via-[#18191c] to-[#111214] overflow-hidden flex flex-col cursor-pointer transition-colors"
          :class="p.isActive ? 'border-[#c7a14a] shadow-[inset_0_1px_0_rgba(243,212,122,0.25)]' : 'border-white/35 hover:border-white/60'"
          @click="openDetail(p)"
        >
          <!-- Foto / Ícono cuadrado moderno con overlays -->
          <div class="relative aspect-square w-full bg-gradient-to-b from-[#17191d] to-[#0f1013] border-b border-white/15 flex items-center justify-center overflow-hidden">
            <img
              v-if="petPortraitUrl(p)"
              :src="petPortraitUrl(p)"
              :alt="p.name"
              class="select-none pointer-events-none transition-transform duration-150 group-hover:scale-105"
              :class="
                petCardArtUrl(p)
                  ? 'w-full h-full object-cover'
                  : 'w-20 h-20 object-contain drop-shadow-[0_4px_8px_rgba(0,0,0,0.75)]'
              "
              draggable="false"
              @error="markPortraitBroken(p.petRegNum)"
            />
            <div
              v-if="petCardArtUrl(p)"
              class="absolute inset-0 bg-gradient-to-b from-black/25 via-transparent to-black/45 pointer-events-none"
            />
            <GameItemIcon
              v-else
              :item-id="p.itemId"
              :item-inx="p.pupIdx"
              :size="56"
            >
              <template #fallback>
                <PawPrint :size="36" class="text-white/50" />
              </template>
            </GameItemIcon>

            <!-- Top-left: Vida (corazón + maxHp) -->
            <div
              class="absolute top-1.5 left-1.5 h-5 px-1.5 rounded bg-black/75 border border-white/20 inline-flex items-center gap-1 text-[10px] font-bold tabular-nums text-white leading-none"
              :title="`HP: ${p.hp} / ${p.maxHp}`"
            >
              <Heart :size="10" class="text-rose-400 fill-rose-400 shrink-0" />
              <span>{{ p.maxHp }}</span>
            </div>

            <!-- Top-right: Tipo de combate (inicial P / A / D) -->
            <div
              class="absolute top-1.5 right-1.5 h-5 min-w-[20px] px-1 rounded bg-black/75 border inline-flex items-center justify-center text-[10px] font-extrabold leading-none"
              :class="modeBadgeClass(p.combatMode)"
              :title="`Modo: ${modeLabel(p.combatMode)}`"
            >
              {{ modeInitial(p.combatMode) }}
            </div>

            <!-- Bottom-left: Indicador activa -->
            <div
              v-if="p.isActive"
              class="absolute bottom-1.5 left-1.5 h-5 px-1.5 rounded bg-emerald-950/90 border border-emerald-400/70 inline-flex items-center text-[9px] font-bold text-emerald-300 leading-none"
            >
              Activa
            </div>

            <!-- Bottom-right: Nivel -->
            <div
              class="absolute bottom-1.5 right-1.5 h-5 px-1.5 rounded bg-black/75 border border-white/20 inline-flex items-center text-[10px] font-extrabold tabular-nums text-[#ffe45e] leading-none"
            >
              Lv.{{ p.level }}
            </div>
          </div>

          <!-- Pie de tarjeta: Nombre + Botón Invocar -->
          <div class="p-2 flex flex-col gap-1.5">
            <div class="text-center min-w-0">
              <div class="text-[12px] font-bold text-white truncate leading-tight [text-shadow:0_1px_1px_#000]">
                {{ p.name }}
              </div>
              <div class="text-[10px] text-slate-400 truncate leading-tight mt-0.5">
                {{ p.speciesName }}
              </div>
            </div>

            <XelionButton
              size="sm"
              block
              :variant="p.isActive ? 'secondary' : 'primary'"
              :disabled="!p.isActive && cooldownSec > 0"
              @click.stop="summonPet(p)"
            >
              <PackageCheck v-if="p.isActive" :size="12" class="shrink-0" />
              <Clock v-else-if="cooldownSec > 0" :size="12" class="shrink-0" />
              <Sparkles v-else :size="12" class="shrink-0" />
              <span>{{ p.isActive ? 'Guardar' : cooldownSec > 0 ? `${cooldownSec}s` : 'Invocar' }}</span>
            </XelionButton>
          </div>
        </div>
      </div>
    </template>
  </div>
</template>
