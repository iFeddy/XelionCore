<script setup lang="ts">
import { computed, onMounted, onUnmounted, ref, watch } from 'vue'
import {
  BookOpen,
  Compass,
  Crown,
  Footprints,
  Heart,
  Lock,
  Search,
  Shield,
  Skull,
  Sparkles,
  Star,
  Swords,
} from 'lucide-vue-next'
import chestIcon from '../../assets/icons/monsterpedia-chest.png'
import cardBgUrl from '../../assets/icons/monsterpedia-card-bg.jpg'
import monsterpediaConfig from '../../../../../data/World/Mob/Monsterpedia.json'
import { getGameMobById, type GameMobAsset } from '../../shared/gameAssets'
import { xelion } from '../../core/bridge/xelion'

interface ConfigMobEntry {
  id: number
  desc: string
}

interface MobServerStats {
  exp: number
  ac: number
  mr: number
  aggressive: boolean
  raceType: number
  rank: number
  str: number
  dex: number
  con: number
  int: number
  men: number
  bleedResi: number
  stunResi: number
  moveSpeedResi: number
  fearResi: number
}

interface SeenRowPayload {
  mobId: number
  killCount?: number
  stats?: MobServerStats
}

interface SeenRecord {
  killCount: number
  stats: MobServerStats | null
}

interface ResolvedMobEntry {
  index: number
  id: number
  desc: string
  seen: boolean
  killCount: number
  asset: GameMobAsset | null
  displayName: string
  level: number
  maxHp: number
  walkSpeed: number
  runSpeed: number
  gradeType: number
  gradeLabel: string
  iconUrl: string
  stats: MobServerStats | null
}

const GRADE_LABELS: Record<number, string> = {
  0: 'Normal',
  1: 'Élite',
  2: 'Héroe',
  3: 'Jefe',
  4: 'Jefe Mundial',
}

type GradeFilter = 'all' | 'normal' | 'elite' | 'boss'
type StatusFilter = 'all' | 'seen' | 'pending'

const initialMobs = (monsterpediaConfig.mobs ?? []) as ConfigMobEntry[]

// Estado real por cuenta sincronizado desde tMonsterpedia + MobInfoServer.shn (0xFC04/0xFC03)
type SeenMapValue = { killCount: number; stats: MobServerStats | null }
const seenMap = ref<Map<number, SeenMapValue>>(new Map())

const searchQuery = ref<string>('')
const gradeFilter = ref<GradeFilter>('all')
const statusFilter = ref<StatusFilter>('all')
const selectedId = ref<number>(initialMobs[0]?.id ?? 0)
const brokenIcons = ref<Set<number>>(new Set())

const entries = computed<ResolvedMobEntry[]>(() => {
  return initialMobs.map((cfg, idx) => {
    const asset = getGameMobById(cfg.id)
    const row = seenMap.value.get(cfg.id)
    const seen = row !== undefined
    const gradeType = asset?.gradeType ?? 0
    return {
      index: idx + 1,
      id: cfg.id,
      desc: cfg.desc,
      seen,
      killCount: row?.killCount ?? 0,
      asset,
      displayName: asset?.name || asset?.inxName || `Monstruo #${cfg.id}`,
      level: asset?.level ?? 1,
      maxHp: asset?.maxHp ?? 0,
      walkSpeed: asset?.walkSpeed ?? 0,
      runSpeed: asset?.runSpeed ?? 0,
      gradeType,
      gradeLabel: GRADE_LABELS[gradeType] ?? 'Normal',
      iconUrl: asset?.iconUrl || '',
      stats: row?.stats ?? null,
    }
  })
})

const filteredEntries = computed<ResolvedMobEntry[]>(() => {
  const q = searchQuery.value.trim().toLowerCase()
  return entries.value.filter((e) => {
    if (statusFilter.value === 'seen' && !e.seen) return false
    if (statusFilter.value === 'pending' && e.seen) return false

    if (gradeFilter.value === 'normal' && e.gradeType !== 0) return false
    if (gradeFilter.value === 'elite' && e.gradeType !== 1 && e.gradeType !== 2) return false
    if (gradeFilter.value === 'boss' && e.gradeType < 3) return false

    if (!q) return true
    const idxCode = `#${String(e.index).padStart(3, '0')}`
    if (!e.seen) return idxCode.includes(q)
    return (
      e.displayName.toLowerCase().includes(q) ||
      String(e.id).includes(q) ||
      idxCode.includes(q)
    )
  })
})

const selectedEntry = computed<ResolvedMobEntry | null>(() => {
  return entries.value.find((e) => e.id === selectedId.value) ?? entries.value[0] ?? null
})

const discoveredCount = computed<number>(() => entries.value.filter((e) => e.seen).length)
const completionPct = computed<number>(() => {
  if (entries.value.length === 0) return 0
  return Math.round((discoveredCount.value / entries.value.length) * 100)
})

const huntGoal = 100
const huntPct = computed<number>(() => {
  if (!selectedEntry.value) return 0
  return Math.min(100, Math.round((selectedEntry.value.killCount / huntGoal) * 100))
})

function fmtNum(n: number): string {
  const v = Number.isFinite(n) ? Math.max(0, Math.floor(n)) : 0
  return String(v).replace(/\B(?=(\d{3})+(?!\d))/g, '.')
}

function fmtIdx(idx: number): string {
  return `#${String(idx).padStart(3, '0')}`
}

function onImgError(id: number): void {
  const next = new Set(brokenIcons.value)
  next.add(id)
  brokenIcons.value = next
}

function onSearchFocus(): void {
  xelion.setKeyboardFocus(true)
}

function onSearchBlur(): void {
  xelion.setKeyboardFocus(false)
}

// Virtualización liviana de la grilla de 2 columnas (mantiene ~12-16 tarjetas en DOM en lugar de cientos,
// clave para que el rasterizador CPU de Ultralight 2.0 mantenga 60 FPS al scrollear).
const GRID_COLS = 2
const GRID_ROW_HEIGHT = 94 // tarjeta (~88px) + gap-1.5 (6px)
const GRID_VIEWPORT_HEIGHT = 400
const GRID_OVERSCAN_ROWS = 1

const gridScrollEl = ref<HTMLElement | null>(null)
const gridScrollTop = ref(0)

function onGridScroll(e: Event): void {
  const el = e.target as HTMLElement | null
  if (el) gridScrollTop.value = el.scrollTop
}

const totalGridRows = computed(() => Math.ceil(filteredEntries.value.length / GRID_COLS))
const totalGridHeight = computed(() => Math.max(0, totalGridRows.value * GRID_ROW_HEIGHT - 6))
const startRow = computed(() =>
  Math.max(0, Math.floor(gridScrollTop.value / GRID_ROW_HEIGHT) - GRID_OVERSCAN_ROWS),
)
const endRow = computed(() =>
  Math.min(
    totalGridRows.value,
    Math.ceil((gridScrollTop.value + GRID_VIEWPORT_HEIGHT) / GRID_ROW_HEIGHT) + GRID_OVERSCAN_ROWS,
  ),
)
const visibleOffsetY = computed(() => startRow.value * GRID_ROW_HEIGHT)
const visibleEntries = computed(() =>
  filteredEntries.value.slice(startRow.value * GRID_COLS, endRow.value * GRID_COLS),
)

watch([gradeFilter, statusFilter, searchQuery], () => {
  gridScrollTop.value = 0
  if (gridScrollEl.value) gridScrollEl.value.scrollTop = 0
})

let offSync: (() => void) | null = null

onMounted(() => {
  offSync = xelion.on<{ seen?: SeenRowPayload[] }>('monsterpedia:sync', (payload) => {
    if (!payload || !Array.isArray(payload.seen)) return
    const next = new Map<number, SeenRecord>()
    for (const row of payload.seen) {
      next.set(row.mobId, {
        killCount: row.killCount ?? 0,
        stats: row.stats ?? null,
      })
    }
    seenMap.value = next
  })

  xelion.send('monsterpedia:requestSync', {})
})

onUnmounted(() => {
  offSync?.()
})
</script>

<template>
  <div class="select-none flex flex-col gap-2 text-[11px] h-[520px]">
    <!-- Barra superior: Categorías (tabs) + Buscador -->
    <div
      class="flex items-center justify-between gap-2 px-2 py-1.5 rounded-lg bg-slate-950/75 border border-[#c7a14a]/35 shrink-0">
      <div class="flex items-center gap-1">
        <button type="button" @click="gradeFilter = 'all'"
          class="flex items-center gap-1 px-2.5 py-1 rounded-md border text-[10px] font-bold uppercase tracking-wide transition-colors cursor-pointer"
          :class="
            gradeFilter === 'all'
              ? 'bg-gradient-to-b from-[#2b529e]/90 to-[#14254a]/90 border-[#ffe45e] text-[#ffe45e]'
              : 'bg-slate-900/60 border-white/10 text-slate-300 hover:border-white/25 hover:text-white'
            ">
          <Compass :size="11" /> Todos
        </button>

        <button type="button" @click="gradeFilter = 'normal'"
          class="flex items-center gap-1 px-2.5 py-1 rounded-md border text-[10px] font-bold uppercase tracking-wide transition-colors cursor-pointer"
          :class="
            gradeFilter === 'normal'
              ? 'bg-gradient-to-b from-[#2b529e]/90 to-[#14254a]/90 border-[#ffe45e] text-[#ffe45e]'
              : 'bg-slate-900/60 border-white/10 text-slate-300 hover:border-white/25 hover:text-white'
            ">
          <Star :size="11" /> Normal
        </button>

        <button type="button" @click="gradeFilter = 'elite'"
          class="flex items-center gap-1 px-2.5 py-1 rounded-md border text-[10px] font-bold uppercase tracking-wide transition-colors cursor-pointer"
          :class="
            gradeFilter === 'elite'
              ? 'bg-gradient-to-b from-[#2b529e]/90 to-[#14254a]/90 border-[#ffe45e] text-[#ffe45e]'
              : 'bg-slate-900/60 border-white/10 text-slate-300 hover:border-white/25 hover:text-white'
            ">
          <Swords :size="11" /> Élite / Héroe
        </button>

        <button type="button" @click="gradeFilter = 'boss'"
          class="flex items-center gap-1 px-2.5 py-1 rounded-md border text-[10px] font-bold uppercase tracking-wide transition-colors cursor-pointer"
          :class="
            gradeFilter === 'boss'
              ? 'bg-gradient-to-b from-[#2b529e]/90 to-[#14254a]/90 border-[#ffe45e] text-[#ffe45e]'
              : 'bg-slate-900/60 border-white/10 text-slate-300 hover:border-white/25 hover:text-white'
            ">
          <Crown :size="11" /> Jefes
        </button>
      </div>

      <div class="relative w-44 shrink-0">
        <Search :size="12" class="absolute left-2 top-1/2 -translate-y-1/2 text-slate-400 pointer-events-none" />
        <input v-model="searchQuery" type="text" placeholder="Buscar mob..."
          class="w-full pl-6 pr-2 py-1 rounded-md bg-slate-900/90 border border-white/15 text-[11px] text-white placeholder-slate-500 focus:outline-none focus:border-[#c7a14a] select-text"
          @focus="onSearchFocus" @blur="onSearchBlur" />
      </div>
    </div>

    <!-- Cuerpo principal en 2 columnas -->
    <div class="grid grid-cols-[30fr_70fr] gap-2.5 flex-1 min-h-0">
      <!-- COLUMNA IZQUIERDA: Progreso + Grilla 2 cols + Filtros de estado -->
      <div class="flex flex-col gap-1.5 min-h-0">
        <!-- Progreso del Bestiario -->
        <div
          class="flex items-center gap-2 px-2.5 py-2 rounded-lg bg-slate-950/75 border border-white shrink-0 overflow-hidden">
          <div class="min-w-0 flex-1">
            <div class="flex items-center justify-between text-[10px]">
              <span class="text-[#ffe45e] tabular-nums">
                {{ discoveredCount }} / {{ entries.length }} ({{ completionPct }}%)
              </span>
            </div>
            <div class="w-full h-2.5 mt-1 rounded bg-slate-900 border border-white/10 overflow-hidden">
              <div class="pedia-bar-fill h-full transition-all duration-500"
                :style="{ width: `${completionPct}%` }" />
            </div>
            <div class="text-[9.5px] text-slate-300 mt-1 leading-none">
              Recompensa 0%
            </div>
          </div>
          <button type="button" title="Recompensas de Monstruopedia"
            class="pedia-chest-btn relative ml-1.5 size-12 shrink-0 flex items-center justify-center"
            :class="completionPct >= 100 ? 'is-ready cursor-pointer' : 'cursor-default'">
            <svg v-if="completionPct >= 100" class="pedia-chest-glow" viewBox="0 0 100 100" aria-hidden="true">
              <defs>
                <radialGradient id="pediaChestRayGrad" cx="50%" cy="50%" r="50%">
                  <stop offset="0%" stop-color="#fff4a8" stop-opacity="0.95" />
                  <stop offset="55%" stop-color="#ffe45e" stop-opacity="0.55" />
                  <stop offset="100%" stop-color="#ffe45e" stop-opacity="0" />
                </radialGradient>
              </defs>
              <g fill="url(#pediaChestRayGrad)">
                <polygon points="50,50 45,2 55,2" />
                <polygon points="50,50 45,2 55,2" transform="rotate(36 50 50)" />
                <polygon points="50,50 45,2 55,2" transform="rotate(72 50 50)" />
                <polygon points="50,50 45,2 55,2" transform="rotate(108 50 50)" />
                <polygon points="50,50 45,2 55,2" transform="rotate(144 50 50)" />
                <polygon points="50,50 45,2 55,2" transform="rotate(180 50 50)" />
                <polygon points="50,50 45,2 55,2" transform="rotate(216 50 50)" />
                <polygon points="50,50 45,2 55,2" transform="rotate(252 50 50)" />
                <polygon points="50,50 45,2 55,2" transform="rotate(288 50 50)" />
                <polygon points="50,50 45,2 55,2" transform="rotate(324 50 50)" />
              </g>
              <g fill="url(#pediaChestRayGrad)" opacity="0.72">
                <polygon points="50,50 47.5,14 52.5,14" transform="rotate(18 50 50)" />
                <polygon points="50,50 47.5,14 52.5,14" transform="rotate(54 50 50)" />
                <polygon points="50,50 47.5,14 52.5,14" transform="rotate(90 50 50)" />
                <polygon points="50,50 47.5,14 52.5,14" transform="rotate(126 50 50)" />
                <polygon points="50,50 47.5,14 52.5,14" transform="rotate(162 50 50)" />
                <polygon points="50,50 47.5,14 52.5,14" transform="rotate(198 50 50)" />
                <polygon points="50,50 47.5,14 52.5,14" transform="rotate(234 50 50)" />
                <polygon points="50,50 47.5,14 52.5,14" transform="rotate(270 50 50)" />
                <polygon points="50,50 47.5,14 52.5,14" transform="rotate(306 50 50)" />
                <polygon points="50,50 47.5,14 52.5,14" transform="rotate(342 50 50)" />
              </g>
            </svg>
            <img :src="chestIcon" alt="Recompensas"
              class="relative z-10 size-12 object-contain -scale-x-100 transition-opacity duration-300"
              :class="completionPct >= 100 ? 'opacity-100' : 'opacity-45'" draggable="false" />
          </button>
        </div>

        <!-- Grilla 2 columnas virtualizada de criaturas -->
        <div ref="gridScrollEl" @scroll.passive="onGridScroll"
          class="flex-1 rounded-lg bg-slate-950/65 border border-white py-1.5 pl-1.5 pr-3.5 overflow-y-auto min-h-0">
          <div v-if="filteredEntries.length > 0" class="relative w-full" :style="{ height: `${totalGridHeight}px` }">
            <div class="grid grid-cols-2 gap-1.5 absolute inset-x-0 top-0"
              :style="{ transform: `translateY(${visibleOffsetY}px)` }">
              <button v-for="mob in visibleEntries" :key="mob.id" type="button" @click="selectedId = mob.id"
                class="relative flex flex-col items-center p-1.5 h-[88px] rounded-md border text-center cursor-pointer bg-center bg-no-repeat overflow-hidden"
                :style="{ backgroundImage: `url(${cardBgUrl})`, backgroundSize: 'auto' }"
                :class="
                  selectedEntry?.id === mob.id
                    ? 'border-[#ffe45e] ring-1 ring-[#ffe45e]/60'
                    : 'border-white/15 hover:border-[#c7a14a]/70'
                  ">
                <div class="w-full flex items-center justify-between text-[8.5px] leading-none mb-1">
                  <span class="font-mono text-[#f3d47a]/90">{{ fmtIdx(mob.index) }}</span>
                  <span v-if="mob.seen" class="px-1 py-0.5 rounded bg-slate-950/75 text-cyan-300 font-bold">
                    Nv.{{ mob.level }}
                  </span>
                </div>

                <!-- Retrato -->
                <div class="relative size-11 rounded-md flex items-center justify-center overflow-hidden border mb-1" :class="
                    mob.seen
                    ? 'bg-[#0f1c33]/85 border-[#c7a14a]/50'
                    : 'bg-slate-950/75 border-white/15'
                  ">
                  <img v-if="mob.seen && mob.iconUrl && !brokenIcons.has(mob.id)" :src="mob.iconUrl"
                    :alt="mob.displayName" class="mob-portrait-crop" draggable="false"
                    @error="onImgError(mob.id)" />
                  <Lock v-else :size="16" class="text-[#c7a14a]/70" />
                </div>

                <div class="w-full text-[10px] font-bold truncate leading-tight"
                  :class="mob.seen ? 'text-white' : 'text-slate-400'">
                  {{ mob.seen ? mob.displayName : 'Desconocido' }}
                </div>
              </button>
            </div>
          </div>

          <div v-else class="h-full flex items-center justify-center text-[10px] text-slate-500">
            Sin resultados
          </div>
        </div>

        <!-- Filtros inferiores de estado -->
        <div class="grid grid-cols-3 gap-1 shrink-0">
          <button type="button" @click="statusFilter = 'all'"
            class="py-1 rounded border text-[9.5px] font-semibold transition-colors cursor-pointer" :class="
              statusFilter === 'all'
                ? 'bg-[#2b529e]/75 border-[#c7a14a] text-[#ffe45e]'
                : 'bg-slate-950/75 border-white/10 text-slate-400 hover:text-white'
              ">
            Todos
          </button>
          <button type="button" @click="statusFilter = 'seen'"
            class="py-1 rounded border text-[9.5px] font-semibold transition-colors cursor-pointer" :class="
              statusFilter === 'seen'
                ? 'bg-[#2b529e]/75 border-[#c7a14a] text-[#ffe45e]'
                : 'bg-slate-950/75 border-white/10 text-slate-400 hover:text-white'
              ">
            Hallados
          </button>
          <button type="button" @click="statusFilter = 'pending'"
            class="py-1 rounded border text-[9.5px] font-semibold transition-colors cursor-pointer" :class="
              statusFilter === 'pending'
                ? 'bg-[#2b529e]/75 border-[#c7a14a] text-[#ffe45e]'
                : 'bg-slate-950/75 border-white/10 text-slate-400 hover:text-white'
              ">
            Pendientes
          </button>
        </div>
      </div>

      <!-- COLUMNA DERECHA: Ficha detallada del monstruo -->
      <div v-if="selectedEntry"
        class="rounded-lg bg-slate-950/70 border border-[#c7a14a]/45 p-3 flex flex-col overflow-y-auto min-h-0">
        <template v-if="selectedEntry.seen">
          <div class="flex flex-col gap-2.5 flex-1">
            <!-- Hero: Vitrina circular + Identidad + Progreso de caza -->
            <div class="flex items-center gap-3.5 pb-2.5 border-b border-[#c7a14a]/25">
              <!-- Retrato destacado -->
              <div
                class="relative size-24 rounded-full p-[3px] shrink-0 bg-gradient-to-b from-[#ffe45e] via-[#c7a14a] to-[#5e4618] shadow-[0_0_16px_rgba(255,228,94,0.22)]">
                <div
                  class="size-full rounded-full overflow-hidden flex items-center justify-center bg-[radial-gradient(circle_at_center,rgba(56,189,248,0.28),#0b101c_72%)] border border-slate-950">
                  <div v-if="selectedEntry.iconUrl && !brokenIcons.has(selectedEntry.id)"
                    class="relative size-[74px] overflow-hidden">
                    <img :src="selectedEntry.iconUrl" :alt="selectedEntry.displayName"
                      class="mob-portrait-crop" draggable="false" @error="onImgError(selectedEntry.id)" />
                  </div>
                  <Skull v-else :size="36" class="text-[#ffe45e]/70" />
                </div>
              </div>

              <!-- Info principal -->
              <div class="min-w-0 flex-1 space-y-1.5">
                <div class="flex items-center justify-between gap-2">
                  <span class="text-[10px] font-mono text-[#f3d47a]">{{ fmtIdx(selectedEntry.index) }}</span>
                  <div class="flex items-center gap-1">
                    <span v-if="selectedEntry.stats"
                      class="px-1.5 py-0.5 rounded-full text-[9px] font-bold uppercase border" :class="
                        selectedEntry.stats.aggressive
                          ? 'bg-red-950/60 border-red-500/40 text-red-300'
                          : 'bg-emerald-950/60 border-emerald-500/40 text-emerald-300'
                        ">
                      {{ selectedEntry.stats.aggressive ? 'Agresivo' : 'Pasivo' }}
                    </span>
                    <span
                      class="px-1.5 py-0.5 rounded-full text-[9px] font-bold uppercase bg-amber-950/50 border border-[#c7a14a]/50 text-[#ffe45e]">
                      {{ selectedEntry.gradeLabel }}
                    </span>
                  </div>
                </div>

                <div>
                  <div class="text-[18px] font-bold text-[#ffe45e] truncate leading-none [text-shadow:0_1px_3px_#000]">
                    {{ selectedEntry.displayName }}
                  </div>
                  <div class="text-[10px] text-slate-300 mt-1">
                    <span class="font-bold text-cyan-200">Nivel {{ selectedEntry.level }}</span>
                    <span v-if="selectedEntry.stats" class="text-slate-400">
                      · Rango {{ selectedEntry.stats.rank }} · Raza {{ selectedEntry.stats.raceType }}
                    </span>
                  </div>
                </div>

                <!-- Progreso de caza -->
                <div class="pt-0.5">
                  <div class="flex items-center justify-between text-[9.5px] mb-1">
                    <span class="text-slate-300 font-semibold flex items-center gap-1">
                      <Skull :size="10" class="text-rose-300" /> Progreso de Caza
                    </span>
                    <span class="font-bold text-[#ffe45e] tabular-nums">
                      {{ fmtNum(selectedEntry.killCount) }} / {{ huntGoal }}
                    </span>
                  </div>
                  <div class="w-full h-1.5 rounded bg-slate-900 border border-white/10 overflow-hidden">
                    <div class="h-full bg-gradient-to-r from-[#b88935] to-[#ffe45e] transition-all"
                      :style="{ width: `${huntPct}%` }" />
                  </div>
                </div>
              </div>
            </div>

            <!-- Barras destacadas de HP y EXP -->
            <div class="grid grid-cols-2 gap-2">
              <div
                class="relative h-6 rounded-md bg-red-950/75 border border-red-500/45 overflow-hidden flex items-center justify-between px-2.5">
                <div class="absolute inset-0 bg-gradient-to-r from-red-700/55 via-red-600/35 to-transparent" />
                <span class="relative flex items-center gap-1 text-red-200 font-bold text-[10px]">
                  <Heart :size="12" class="shrink-0" /> HP
                </span>
                <span class="relative font-bold text-white tabular-nums [text-shadow:0_1px_2px_#000]">
                  {{ fmtNum(selectedEntry.maxHp) }}
                </span>
              </div>

              <div
                class="relative h-6 rounded-md bg-amber-950/65 border border-[#c7a14a]/55 overflow-hidden flex items-center justify-between px-2.5">
                <div class="absolute inset-0 bg-gradient-to-r from-[#b88935]/50 via-[#ffe45e]/20 to-transparent" />
                <span class="relative flex items-center gap-1 text-[#ffe45e] font-bold text-[10px]">
                  <Sparkles :size="12" class="shrink-0" /> EXP
                </span>
                <span class="relative font-bold text-white tabular-nums [text-shadow:0_1px_2px_#000]">
                  {{ selectedEntry.stats ? `+${fmtNum(selectedEntry.stats.exp)}` : '—' }}
                </span>
              </div>
            </div>

            <!-- Defensas, Velocidad y Derrotados (filas limpias) -->
            <div class="grid grid-cols-2 gap-x-3 gap-y-1 px-2.5 py-2 rounded-md bg-slate-900/75 border border-white/10">
              <div class="flex items-center justify-between border-b border-white/5 pb-1">
                <span class="flex items-center gap-1.5 text-slate-300">
                  <Shield :size="11" class="text-sky-300 shrink-0" /> Def. Física (AC)
                </span>
                <span class="font-bold text-white tabular-nums">
                  {{ selectedEntry.stats ? fmtNum(selectedEntry.stats.ac) : '—' }}
                </span>
              </div>

              <div class="flex items-center justify-between border-b border-white/5 pb-1">
                <span class="flex items-center gap-1.5 text-slate-300">
                  <Swords :size="11" class="text-purple-300 shrink-0" /> Def. Mágica (MR)
                </span>
                <span class="font-bold text-white tabular-nums">
                  {{ selectedEntry.stats ? fmtNum(selectedEntry.stats.mr) : '—' }}
                </span>
              </div>

              <div class="flex items-center justify-between pt-0.5">
                <span class="flex items-center gap-1.5 text-slate-300">
                  <Footprints :size="11" class="text-amber-300 shrink-0" /> Velocidad
                </span>
                <span class="font-bold text-white tabular-nums">
                  {{ selectedEntry.walkSpeed }} / {{ selectedEntry.runSpeed }}
                </span>
              </div>

              <div class="flex items-center justify-between pt-0.5">
                <span class="flex items-center gap-1.5 text-slate-300">
                  <Skull :size="11" class="text-rose-300 shrink-0" /> Derrotados
                </span>
                <span class="font-bold text-white tabular-nums">{{ fmtNum(selectedEntry.killCount) }}</span>
              </div>
            </div>

            <!-- Atributos base en tira unificada -->
            <div v-if="selectedEntry.stats"
              class="grid grid-cols-5 divide-x divide-white/10 rounded-md bg-slate-900/75 border border-white/10 py-1.5 text-center">
              <div>
                <div class="text-[8.5px] font-bold text-[#f3d47a]/80">STR</div>
                <div class="text-[11px] font-bold text-white tabular-nums">{{ selectedEntry.stats.str }}</div>
              </div>
              <div>
                <div class="text-[8.5px] font-bold text-[#f3d47a]/80">DEX</div>
                <div class="text-[11px] font-bold text-white tabular-nums">{{ selectedEntry.stats.dex }}</div>
              </div>
              <div>
                <div class="text-[8.5px] font-bold text-[#f3d47a]/80">CON</div>
                <div class="text-[11px] font-bold text-white tabular-nums">{{ selectedEntry.stats.con }}</div>
              </div>
              <div>
                <div class="text-[8.5px] font-bold text-[#f3d47a]/80">INT</div>
                <div class="text-[11px] font-bold text-white tabular-nums">{{ selectedEntry.stats.int }}</div>
              </div>
              <div>
                <div class="text-[8.5px] font-bold text-[#f3d47a]/80">MEN</div>
                <div class="text-[11px] font-bold text-white tabular-nums">{{ selectedEntry.stats.men }}</div>
              </div>
            </div>

            <!-- Resistencias en tira compacta -->
            <div v-if="selectedEntry.stats"
              class="grid grid-cols-4 divide-x divide-white/10 rounded-md bg-slate-900/60 border border-white/10 py-1 text-center text-[10px]">
              <div class="px-1 flex items-center justify-center gap-1">
                <span class="text-slate-400">Sangrado</span>
                <span class="font-bold text-slate-200 tabular-nums">{{ selectedEntry.stats.bleedResi }}%</span>
              </div>
              <div class="px-1 flex items-center justify-center gap-1">
                <span class="text-slate-400">Aturdir</span>
                <span class="font-bold text-slate-200 tabular-nums">{{ selectedEntry.stats.stunResi }}%</span>
              </div>
              <div class="px-1 flex items-center justify-center gap-1">
                <span class="text-slate-400">Lentitud</span>
                <span class="font-bold text-slate-200 tabular-nums">{{ selectedEntry.stats.moveSpeedResi }}%</span>
              </div>
              <div class="px-1 flex items-center justify-center gap-1">
                <span class="text-slate-400">Miedo</span>
                <span class="font-bold text-slate-200 tabular-nums">{{ selectedEntry.stats.fearResi }}%</span>
              </div>
            </div>

            <!-- Notas del Bestiario -->
            <div class="flex-1 rounded-md bg-slate-900/75 border border-[#c7a14a]/25 p-2.5">
              <div
                class="flex items-center gap-1.5 text-[9.5px] font-bold uppercase tracking-wider text-[#f3d47a] mb-1">
                <BookOpen :size="11" class="shrink-0" /> Notas del Bestiario
              </div>
              <p class="text-[10.5px] leading-relaxed text-slate-200">
                {{ selectedEntry.desc }}
              </p>
            </div>
          </div>
        </template>

        <!-- Estado no descubierto -->
        <template v-else>
          <div class="flex-1 flex flex-col items-center justify-center text-center px-4 py-6">
            <div
              class="size-20 rounded-full bg-slate-900/90 border-2 border-[#c7a14a]/40 flex items-center justify-center mb-3">
              <Lock :size="30" class="text-[#c7a14a]/65" />
            </div>
            <div class="text-[10px] font-mono text-[#f3d47a]/70">{{ fmtIdx(selectedEntry.index) }}</div>
            <div class="text-sm font-bold text-slate-200 mt-0.5">Criatura Desconocida</div>
            <p class="text-[11px] text-slate-400 mt-1.5 max-w-[260px] leading-relaxed">
              Aún no registraste este monstruo en tu cuenta. Explora el mundo y enfréntalo para desbloquear su ficha.
            </p>
          </div>
        </template>
      </div>
    </div>
  </div>
</template>

<style scoped>
.pedia-bar-fill {
  background: linear-gradient(90deg,
      #b88935 0%,
      #f3d47a 35%,
      #fff4b8 50%,
      #f3d47a 65%,
      #b88935 100%);
  background-size: 200% 100%;
  animation: pediaBarShimmer 2.4s linear infinite;
}

@keyframes pediaBarShimmer {
  0% {
    background-position: 200% 0;
  }

  100% {
    background-position: -200% 0;
  }
}

.pedia-chest-glow {
  position: absolute;
  inset: -10px;
  width: calc(100% + 20px);
  height: calc(100% + 20px);
  pointer-events: none;
  opacity: 1;
  animation: pediaChestRays 6s linear infinite;
}

@keyframes pediaChestRays {
  0% {
    transform: rotate(0deg);
  }

  100% {
    transform: rotate(360deg);
  }
}

/* Todos los MobPortrait/*.png oficiales son 64x64 con el retrato útil en (0,0)..(38,38):
   64 / 38 = 168.42%, recortando exactamente el sub-rectángulo superior izquierdo como Fiesta.exe. */
.mob-portrait-crop {
  position: absolute;
  top: 0;
  left: 0;
  width: 168.42%;
  height: 168.42%;
  max-width: none;
  object-fit: fill;
}
</style>
