<script setup lang="ts">
import { computed, onMounted, onUnmounted, ref } from 'vue'
import { BookOpen, Footprints, Heart, HelpCircle, Search, Shield, Skull, Sparkles, Swords } from 'lucide-vue-next'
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

// Estado real por cuenta sincronizado desde tMonsterpedia + MobInfoServer.shn (0xFC04/0xFC03)
const seenMap = ref<Map<number, { killCount: number; stats: MobServerStats | null }>>(new Map())

const searchQuery = ref('')
const selectedId = ref<number>((monsterpediaConfig.mobs as ConfigMobEntry[])[0]?.id ?? 0)
const brokenIcons = ref<Set<number>>(new Set())

const entries = computed<ResolvedMobEntry[]>(() => {
  const list = (monsterpediaConfig.mobs ?? []) as ConfigMobEntry[]
  return list.map((cfg, idx) => {
    const asset = getGameMobById(cfg.id)
    const row = seenMap.value.get(cfg.id)
    const seen = row !== undefined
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
      gradeLabel: GRADE_LABELS[asset?.gradeType ?? 0] ?? 'Normal',
      iconUrl: asset?.iconUrl || '',
      stats: row?.stats ?? null,
    }
  })
})

const filteredEntries = computed(() => {
  const q = searchQuery.value.trim().toLowerCase()
  if (!q) return entries.value
  return entries.value.filter((e) => {
    if (!e.seen) return `#${String(e.index).padStart(3, '0')}`.includes(q)
    return (
      e.displayName.toLowerCase().includes(q) ||
      String(e.id).includes(q) ||
      `#${String(e.index).padStart(3, '0')}`.includes(q)
    )
  })
})

const selectedEntry = computed<ResolvedMobEntry | null>(() => {
  return entries.value.find((e) => e.id === selectedId.value) ?? entries.value[0] ?? null
})

const discoveredCount = computed(() => entries.value.filter((e) => e.seen).length)
const completionPct = computed(() => {
  if (entries.value.length === 0) return 0
  return Math.round((discoveredCount.value / entries.value.length) * 100)
})

function fmtNum(n: number): string {
  const v = Number.isFinite(n) ? Math.max(0, Math.floor(n)) : 0
  return String(v).replace(/\B(?=(\d{3})+(?!\d))/g, '.')
}

function fmtIdx(idx: number): string {
  return `#${String(idx).padStart(3, '0')}`
}

function onImgError(id: number) {
  const next = new Set(brokenIcons.value)
  next.add(id)
  brokenIcons.value = next
}

let offSync: (() => void) | null = null

onMounted(() => {
  offSync = xelion.on<{ seen?: SeenRowPayload[] }>('monsterpedia:sync', (payload) => {
    if (!payload || !Array.isArray(payload.seen)) return
    const next = new Map<number, { killCount: number; stats: MobServerStats | null }>()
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
  <div class="select-none space-y-2.5 text-[11px]">
    <!-- Barra superior estilo Bestiario -->
    <div class="flex items-center justify-between gap-3 pb-2 border-b border-white/10">
      <div class="flex items-center gap-2 min-w-0">
        <BookOpen :size="16" class="text-[#ffe45e] shrink-0" />
        <div class="min-w-0">
          <div class="text-[11px] font-bold text-[#ffe45e] leading-tight [text-shadow:0_1px_1px_#000]">
            Registro de Criaturas de Isya
          </div>
          <div class="flex items-center gap-2 mt-1">
            <div class="w-28 h-1.5 rounded-full bg-slate-900 border border-white/10 overflow-hidden">
              <div
                class="h-full bg-gradient-to-r from-[#b88935] to-[#ffe45e] transition-all"
                :style="{ width: `${completionPct}%` }"
              />
            </div>
            <span class="text-[10px] text-slate-300 font-semibold">
              {{ discoveredCount }} / {{ entries.length }} ({{ completionPct }}%)
            </span>
          </div>
        </div>
      </div>

      <!-- Buscador -->
      <div class="relative w-40 shrink-0">
        <Search :size="12" class="absolute left-2 top-1/2 -translate-y-1/2 text-slate-400 pointer-events-none" />
        <input
          v-model="searchQuery"
          type="text"
          placeholder="Buscar mob..."
          class="w-full pl-6 pr-2 py-1 rounded-md bg-slate-950/85 border border-white/15 text-[11px] text-white placeholder-slate-500 focus:outline-none focus:border-[#c7a14a] select-text"
          @focus="xelion.setKeyboardFocus(true)"
          @blur="xelion.setKeyboardFocus(false)"
        />
      </div>
    </div>

    <!-- Dos columnas: Índice (izquierda) + Ficha Bestiario (derecha) -->
    <div class="grid grid-cols-[190px_1fr] gap-2.5 h-[360px]">
      <!-- Lista numerada -->
      <div class="rounded-lg bg-slate-950/65 border border-white/10 p-1.5 overflow-y-auto space-y-1">
        <button
          v-for="mob in filteredEntries"
          :key="mob.id"
          type="button"
          @click="selectedId = mob.id"
          class="w-full flex items-center gap-2 px-2 py-1.5 rounded-md border text-left transition-colors cursor-pointer"
          :class="
            selectedEntry?.id === mob.id
              ? 'bg-gradient-to-r from-[#2b529e]/80 to-[#14254a]/80 border-[#c7a14a] text-white'
              : 'bg-slate-900/55 border-transparent hover:bg-slate-800/70 hover:border-white/15 text-slate-200'
          "
        >
          <!-- Mini retrato -->
          <div
            class="size-7 rounded bg-slate-950/90 border border-white/15 flex items-center justify-center shrink-0 overflow-hidden"
          >
            <img
              v-if="mob.seen && mob.iconUrl && !brokenIcons.has(mob.id)"
              :src="mob.iconUrl"
              :alt="mob.displayName"
              class="size-full object-cover"
              draggable="false"
              @error="onImgError(mob.id)"
            />
            <HelpCircle v-else :size="14" class="text-slate-500" />
          </div>

          <div class="min-w-0 flex-1">
            <div class="flex items-center justify-between gap-1">
              <span class="text-[9px] font-mono text-[#f3d47a]/80">{{ fmtIdx(mob.index) }}</span>
              <span v-if="mob.seen" class="text-[9px] text-cyan-300 font-semibold">Nv.{{ mob.level }}</span>
            </div>
            <div class="text-[11px] font-bold truncate leading-tight" :class="mob.seen ? 'text-white' : 'text-slate-500'">
              {{ mob.seen ? mob.displayName : '???' }}
            </div>
          </div>
        </button>

        <div v-if="filteredEntries.length === 0" class="py-8 text-center text-[10px] text-slate-500">
          Sin resultados
        </div>
      </div>

      <!-- Página de detalle -->
      <div
        v-if="selectedEntry"
        class="rounded-lg bg-slate-950/65 border border-[#c7a14a]/40 p-3 flex flex-col justify-between overflow-y-auto"
      >
        <template v-if="selectedEntry.seen">
          <div class="space-y-2">
            <!-- Encabezado con retrato -->
            <div class="flex items-center gap-3 pb-2 border-b border-white/10">
              <div
                class="size-14 rounded-lg bg-gradient-to-b from-[#1d2742] to-[#0b101c] border-2 border-[#c7a14a]/80 flex items-center justify-center shrink-0 overflow-hidden"
              >
                <img
                  v-if="selectedEntry.iconUrl && !brokenIcons.has(selectedEntry.id)"
                  :src="selectedEntry.iconUrl"
                  :alt="selectedEntry.displayName"
                  class="size-full object-cover"
                  draggable="false"
                  @error="onImgError(selectedEntry.id)"
                />
                <Skull v-else :size="26" class="text-[#ffe45e]/70" />
              </div>

              <div class="min-w-0 flex-1">
                <div class="flex items-center gap-2 text-[10px]">
                  <span class="font-mono text-[#f3d47a]">{{ fmtIdx(selectedEntry.index) }}</span>
                  <span class="font-semibold text-amber-200">{{ selectedEntry.gradeLabel }}</span>
                  <span
                    v-if="selectedEntry.stats"
                    class="font-semibold"
                    :class="selectedEntry.stats.aggressive ? 'text-red-400' : 'text-emerald-300'"
                  >
                    · {{ selectedEntry.stats.aggressive ? 'Agresivo' : 'Pasivo' }}
                  </span>
                </div>
                <div class="text-[15px] font-bold text-[#ffe45e] truncate leading-tight mt-0.5 [text-shadow:0_1px_2px_#000]">
                  {{ selectedEntry.displayName }}
                </div>
                <div class="flex items-center gap-2 mt-0.5 text-[10px] text-slate-300">
                  <span class="font-bold text-cyan-200">Nivel {{ selectedEntry.level }}</span>
                  <span v-if="selectedEntry.stats" class="text-slate-400">
                    · Rango {{ selectedEntry.stats.rank }} · Raza {{ selectedEntry.stats.raceType }}
                  </span>
                </div>
              </div>
            </div>

            <!-- Stats principales (HP, EXP, AC, MR, Velocidad, Derrotados) -->
            <div class="grid grid-cols-2 gap-1.5">
              <div class="flex items-center justify-between px-2 py-1 rounded-md bg-red-950/55 border border-red-500/35">
                <span class="flex items-center gap-1 text-red-300 font-semibold">
                  <Heart :size="11" class="shrink-0" /> HP
                </span>
                <span class="font-bold text-white tabular-nums">{{ fmtNum(selectedEntry.maxHp) }}</span>
              </div>

              <div class="flex items-center justify-between px-2 py-1 rounded-md bg-amber-950/45 border border-amber-500/35">
                <span class="flex items-center gap-1 text-[#ffe45e] font-semibold">
                  <Sparkles :size="11" class="shrink-0" /> EXP
                </span>
                <span class="font-bold text-white tabular-nums">
                  {{ selectedEntry.stats ? fmtNum(selectedEntry.stats.exp) : '—' }}
                </span>
              </div>

              <div class="flex items-center justify-between px-2 py-1 rounded-md bg-slate-900/80 border border-white/10">
                <span class="flex items-center gap-1 text-slate-300">
                  <Shield :size="11" class="text-sky-300 shrink-0" /> Def. Física (AC)
                </span>
                <span class="font-bold text-white tabular-nums">
                  {{ selectedEntry.stats ? fmtNum(selectedEntry.stats.ac) : '—' }}
                </span>
              </div>

              <div class="flex items-center justify-between px-2 py-1 rounded-md bg-slate-900/80 border border-white/10">
                <span class="flex items-center gap-1 text-slate-300">
                  <Swords :size="11" class="text-purple-300 shrink-0" /> Def. Mágica (MR)
                </span>
                <span class="font-bold text-white tabular-nums">
                  {{ selectedEntry.stats ? fmtNum(selectedEntry.stats.mr) : '—' }}
                </span>
              </div>

              <div class="flex items-center justify-between px-2 py-1 rounded-md bg-slate-900/80 border border-white/10">
                <span class="flex items-center gap-1 text-slate-300">
                  <Footprints :size="11" class="text-amber-300 shrink-0" /> Velocidad
                </span>
                <span class="font-bold text-white tabular-nums">{{ selectedEntry.walkSpeed }} / {{ selectedEntry.runSpeed }}</span>
              </div>

              <div class="flex items-center justify-between px-2 py-1 rounded-md bg-slate-900/80 border border-white/10">
                <span class="flex items-center gap-1 text-slate-300">
                  <Skull :size="11" class="text-rose-300 shrink-0" /> Derrotados
                </span>
                <span class="font-bold text-white tabular-nums">{{ fmtNum(selectedEntry.killCount) }}</span>
              </div>
            </div>

            <!-- Atributos base (STR / DEX / CON / INT / MEN) -->
            <div v-if="selectedEntry.stats" class="grid grid-cols-5 gap-1 text-center">
              <div class="rounded bg-slate-900/80 border border-white/10 py-1">
                <div class="text-[9px] font-bold text-slate-400">STR</div>
                <div class="text-[11px] font-bold text-white tabular-nums">{{ selectedEntry.stats.str }}</div>
              </div>
              <div class="rounded bg-slate-900/80 border border-white/10 py-1">
                <div class="text-[9px] font-bold text-slate-400">DEX</div>
                <div class="text-[11px] font-bold text-white tabular-nums">{{ selectedEntry.stats.dex }}</div>
              </div>
              <div class="rounded bg-slate-900/80 border border-white/10 py-1">
                <div class="text-[9px] font-bold text-slate-400">CON</div>
                <div class="text-[11px] font-bold text-white tabular-nums">{{ selectedEntry.stats.con }}</div>
              </div>
              <div class="rounded bg-slate-900/80 border border-white/10 py-1">
                <div class="text-[9px] font-bold text-slate-400">INT</div>
                <div class="text-[11px] font-bold text-white tabular-nums">{{ selectedEntry.stats.int }}</div>
              </div>
              <div class="rounded bg-slate-900/80 border border-white/10 py-1">
                <div class="text-[9px] font-bold text-slate-400">MEN</div>
                <div class="text-[11px] font-bold text-white tabular-nums">{{ selectedEntry.stats.men }}</div>
              </div>
            </div>

            <!-- Resistencias -->
            <div v-if="selectedEntry.stats" class="grid grid-cols-4 gap-1 text-center">
              <div class="rounded bg-slate-900/70 border border-white/10 py-1">
                <div class="text-[8.5px] font-semibold text-slate-400">Sangrado</div>
                <div class="text-[10.5px] font-bold text-slate-200 tabular-nums">{{ selectedEntry.stats.bleedResi }}%</div>
              </div>
              <div class="rounded bg-slate-900/70 border border-white/10 py-1">
                <div class="text-[8.5px] font-semibold text-slate-400">Aturdir</div>
                <div class="text-[10.5px] font-bold text-slate-200 tabular-nums">{{ selectedEntry.stats.stunResi }}%</div>
              </div>
              <div class="rounded bg-slate-900/70 border border-white/10 py-1">
                <div class="text-[8.5px] font-semibold text-slate-400">Lentitud</div>
                <div class="text-[10.5px] font-bold text-slate-200 tabular-nums">{{ selectedEntry.stats.moveSpeedResi }}%</div>
              </div>
              <div class="rounded bg-slate-900/70 border border-white/10 py-1">
                <div class="text-[8.5px] font-semibold text-slate-400">Miedo</div>
                <div class="text-[10.5px] font-bold text-slate-200 tabular-nums">{{ selectedEntry.stats.fearResi }}%</div>
              </div>
            </div>

            <!-- Descripción del Bestiario -->
            <div class="rounded-md bg-slate-900/75 border border-white/10 p-2">
              <div class="flex items-center gap-1 text-[9.5px] font-bold uppercase tracking-wider text-[#f3d47a] mb-0.5">
                <BookOpen :size="10" class="shrink-0" /> Notas del Bestiario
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
              class="size-16 rounded-full bg-slate-900/90 border border-white/15 flex items-center justify-center mb-3"
            >
              <HelpCircle :size="30" class="text-slate-500" />
            </div>
            <div class="text-[10px] font-mono text-slate-400">{{ fmtIdx(selectedEntry.index) }}</div>
            <div class="text-sm font-bold text-slate-300 mt-0.5">Criatura Desconocida</div>
            <p class="text-[11px] text-slate-400 mt-1.5 max-w-[240px] leading-relaxed">
              Aún no registraste este monstruo en tu cuenta. Explora el mundo y enfréntalo para desbloquear su ficha.
            </p>
          </div>
        </template>
      </div>
    </div>
  </div>
</template>
