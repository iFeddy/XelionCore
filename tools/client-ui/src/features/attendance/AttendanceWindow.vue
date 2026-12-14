<script setup lang="ts">
import { computed, onMounted, onUnmounted, ref } from 'vue'
import { Award, Check, Clock } from 'lucide-vue-next'
import { xelion } from '../../core/bridge/xelion'
import rewardConfig from '../../../../../data/World/Attendance/AttendanceReward.json'
import { getAttendanceMilestones, getGameItemByInx, type GameItemAsset } from '../../shared/gameAssets'
import GameItemIcon from '../../shared/components/GameItemIcon.vue'
import GameItemTooltip, { type DeliveryStatus } from '../../shared/components/GameItemTooltip.vue'
import type { DayReward, MilestoneReward } from './types'
import AttendanceDaySlot from './AttendanceDaySlot.vue'
import RewardBurst from './RewardBurst.vue'

interface SyncPayload {
  curIndex?: number
  keepSeconds?: number
  elapsedSeconds?: number
  earnedDays?: number[]
  claimedRewards?: number[]
}

const DEFAULT_KEEP_SECONDS = (rewardConfig.joinKeepMinutes ?? 30) * 60

const initialDay = Math.min(new Date().getDate(), 28)
const curIndex = ref<number>(new Date().getDate() <= 28 ? initialDay - 1 : 28)
const keepSeconds = ref<number>(DEFAULT_KEEP_SECONDS)
const remainingSeconds = ref<number>(DEFAULT_KEEP_SECONDS)
const earnedSet = ref<Set<number>>(new Set())
const claimedSet = ref<Set<number>>(new Set())

const burstKey = ref<number | null>(null)
let burstTimer: ReturnType<typeof setTimeout> | null = null
let countdownTimer: ReturnType<typeof setInterval> | null = null
let lastClickedRewardId = 0

interface ActiveTooltip {
  x: number
  y: number
  item: GameItemAsset | null
  fallbackName: string
  quantity: number
  status: DeliveryStatus
  requirement?: string
}

const tooltip = ref<ActiveTooltip | null>(null)
const milestoneAssets = ref<Record<number, GameItemAsset>>({})

function dayDeliveryStatus(d: DayReward): DeliveryStatus {
  if (d.claimed) return 'claimed'
  if (d.claimable) return 'claimable'
  if (d.todayPending) return 'pending'
  if (d.missed) return 'missed'
  return 'locked'
}

function milestoneDeliveryStatus(m: MilestoneReward): DeliveryStatus {
  if (m.claimed) return 'claimed'
  if (m.claimable) return 'claimable'
  return 'locked'
}

function onDayHoverStart(item: DayReward, ev: MouseEvent) {
  tooltip.value = {
    x: ev.clientX,
    y: ev.clientY,
    item: item.asset ?? null,
    fallbackName: item.reward,
    quantity: item.quantity,
    status: dayDeliveryStatus(item),
    requirement: item.label,
  }
}

function onMilestoneHoverStart(m: MilestoneReward, ev: MouseEvent) {
  tooltip.value = {
    x: ev.clientX,
    y: ev.clientY,
    item: m.asset ?? null,
    fallbackName: m.label,
    quantity: m.quantity,
    status: milestoneDeliveryStatus(m),
    requirement: m.requirement,
  }
}

function onTooltipMove(ev: MouseEvent) {
  if (!tooltip.value) return
  tooltip.value = {
    ...tooltip.value,
    x: ev.clientX,
    y: ev.clientY,
  }
}

function onTooltipEnd() {
  tooltip.value = null
}

function triggerBurst(key: number) {
  if (burstTimer) clearTimeout(burstTimer)
  burstKey.value = key
  burstTimer = setTimeout(() => {
    burstKey.value = null
    burstTimer = null
  }, 750)
}

function formatHMS(totalSec: number): string {
  const s = Math.max(0, Math.floor(totalSec))
  const hh = String(Math.floor(s / 3600)).padStart(2, '0')
  const mm = String(Math.floor((s % 3600) / 60)).padStart(2, '0')
  const ss = String(s % 60).padStart(2, '0')
  return `${hh}:${mm}:${ss}`
}

const isOutsideCycle = computed(() => curIndex.value >= 28)
const todayNumber = computed(() => (curIndex.value < 28 ? curIndex.value + 1 : 29))
const isTodayEarned = computed(() => !isOutsideCycle.value && earnedSet.value.has(todayNumber.value))

const statusText = computed(() => {
  if (isOutsideCycle.value) {
    return 'Ciclo mensual completado (días 29–31 sin conteo)'
  }
  if (isTodayEarned.value) {
    return 'Tiempo Restante: 00:00:00 (¡Día completado!)'
  }
  return `Tiempo Restante: ${formatHMS(remainingSeconds.value)}`
})

const days = computed<DayReward[]>(() => {
  return Array.from({ length: 28 }, (_, idx) => {
    const day = idx + 1
    const cfg = rewardConfig.daily.find((d) => d.day === day)
    const itemInx = cfg?.itemInx ?? ''
    const asset = getGameItemByInx(itemInx)
    const earned = earnedSet.value.has(day)
    const claimed = claimedSet.value.has(day)
    const claimable = earned && !claimed
    const todayPending = !isOutsideCycle.value && day === todayNumber.value && !earned && !claimed
    const missed = day < todayNumber.value && !earned && !claimed

    return {
      day,
      rewardId: day,
      itemInx,
      label: `Día ${day}`,
      reward: asset?.name || cfg?.label || `Recompensa Día ${day}`,
      quantity: cfg?.quantity ?? 1,
      icon: cfg?.icon || asset?.iconUrl || undefined,
      asset,
      earned,
      claimed,
      claimable,
      todayPending,
      missed,
    }
  })
})

const milestones = computed<MilestoneReward[]>(() => {
  const earned = earnedSet.value
  const claimed = claimedSet.value

  const defs = [
    { rewardId: 101, requirement: 'Semana 1 (Días 1–7)', check: () => [1, 2, 3, 4, 5, 6, 7].every((d) => earned.has(d)) },
    { rewardId: 102, requirement: 'Semana 2 (Días 8–14)', check: () => [8, 9, 10, 11, 12, 13, 14].every((d) => earned.has(d)) },
    { rewardId: 103, requirement: 'Semana 3 (Días 15–21)', check: () => [15, 16, 17, 18, 19, 20, 21].every((d) => earned.has(d)) },
    { rewardId: 128, requirement: 'Mes Completo (28 Días)', check: () => earned.size >= 28 },
  ]

  return defs.map((def) => {
    const cfg = rewardConfig.milestones.find((m) => m.rewardId === def.rewardId)
    const asset = milestoneAssets.value[def.rewardId] ?? null
    const isClaimed = claimed.has(def.rewardId)
    const isUnlocked = def.check()
    return {
      rewardId: def.rewardId,
      label: cfg?.label ?? asset?.name ?? def.requirement,
      requirement: def.requirement,
      quantity: 1,
      icon: cfg?.icon || asset?.iconUrl || undefined,
      asset,
      unlocked: isUnlocked,
      claimed: isClaimed,
      claimable: isUnlocked && !isClaimed,
    }
  })
})

const earnedCount = computed(() => earnedSet.value.size)

function onClaimDay(item: DayReward) {
  if (!item.claimable) return
  lastClickedRewardId = item.rewardId
  xelion.send('attendance:claim', { index: item.day - 1, rewardId: item.rewardId })
}

function onClaimMilestone(item: MilestoneReward) {
  if (!item.claimable) return
  lastClickedRewardId = item.rewardId
  xelion.send('attendance:claim', { index: 0, rewardId: item.rewardId })
}

function applySync(data?: SyncPayload) {
  if (!data) return
  if (typeof data.curIndex === 'number') {
    curIndex.value = data.curIndex
  }
  const keep = typeof data.keepSeconds === 'number' && data.keepSeconds > 0 ? data.keepSeconds : DEFAULT_KEEP_SECONDS
  keepSeconds.value = keep

  const earned = new Set<number>(data.earnedDays ?? [])
  earnedSet.value = earned
  claimedSet.value = new Set<number>(data.claimedRewards ?? [])

  const today = curIndex.value < 28 ? curIndex.value + 1 : 29
  if (curIndex.value >= 28 || earned.has(today)) {
    remainingSeconds.value = 0
  } else {
    const elapsed = typeof data.elapsedSeconds === 'number' ? Math.max(0, data.elapsedSeconds) : 0
    remainingSeconds.value = Math.max(0, keep - elapsed)
  }
}

let offClaim: (() => void) | null = null
let offSync: (() => void) | null = null

onMounted(() => {
  milestoneAssets.value = getAttendanceMilestones()

  offSync = xelion.on<SyncPayload>('attendance:sync', (data) => {
    applySync(data)
  })

  offClaim = xelion.on<{ ok?: boolean; rewardId?: number }>('attendance:claimed', (res) => {
    if (res && res.ok === false) return
    const targetRewardId = res?.rewardId ?? lastClickedRewardId
    if (!targetRewardId) return

    const next = new Set(claimedSet.value)
    next.add(targetRewardId)
    claimedSet.value = next
    triggerBurst(targetRewardId)
  })

  countdownTimer = setInterval(() => {
    if (!isOutsideCycle.value && !isTodayEarned.value && remainingSeconds.value > 0) {
      remainingSeconds.value -= 1
    }
  }, 1000)

  xelion.send('attendance:requestSync', {})
})

onUnmounted(() => {
  tooltip.value = null
  offSync?.()
  offClaim?.()
  if (burstTimer) clearTimeout(burstTimer)
  if (countdownTimer) clearInterval(countdownTimer)
})
</script>

<template>
  <div class="select-none">
    <!-- Encabezado y contador en tiempo real -->
    <div class="flex items-start justify-between gap-2 pb-2.5">
      <div
        class="inline-flex items-center gap-1.5 px-2.5 py-1 rounded-md border text-[11px] font-bold tracking-tight [text-shadow:0_1px_1px_#000]"
        :class="
          isTodayEarned
            ? 'bg-emerald-950/75 border-emerald-500/60 text-emerald-300'
            : 'bg-slate-900/80 border-cyan-500/45 text-cyan-200'
        "
      >
        <Clock :size="13" :stroke-width="2.2" />
        <span>{{ statusText }}</span>
      </div>

      <div class="text-right">
        <div class="text-sm font-bold text-white leading-tight [text-shadow:0_1px_1px_#000]">
          Asistencia Diaria (28 Días)
        </div>
        <p class="text-[10px] font-light text-slate-200 [text-shadow:0_1px_1px_#000]">
          Jugá 30 min diarios para habilitar el cofre del día y los premios semanales.
        </p>
      </div>
    </div>

    <!-- Grilla 7x4 (28 días) -->
    <div class="grid grid-cols-7 gap-1.5">
      <AttendanceDaySlot
        v-for="d in days"
        :key="d.day"
        :item="d"
        :bursting="burstKey === d.rewardId"
        @claim="onClaimDay"
        @hover-start="onDayHoverStart"
        @hover-move="onTooltipMove"
        @hover-end="onTooltipEnd"
      />
    </div>

    <!-- 4 Regalos de hito: Semana 1, Semana 2, Semana 3 y Día 28 -->
    <div class="mt-3 pt-2.5 border-t border-white/10">
      <div class="text-[11px] font-bold text-[#ffe45e] mb-1.5 [text-shadow:0_1px_1px_#000]">
        Cofres de Hito Mensual
      </div>
      <div class="grid grid-cols-4 gap-1.5">
        <button
          v-for="m in milestones"
          :key="m.rewardId"
          type="button"
          @click="onClaimMilestone(m)"
          @mouseenter="onMilestoneHoverStart(m, $event)"
          @mousemove="onTooltipMove"
          @mouseleave="onTooltipEnd"
          class="relative rounded-lg px-2 py-1.5 flex items-center gap-2 text-left transition-colors"
          :class="[
            burstKey === m.rewardId ? 'z-30' : '',
            m.claimed
              ? 'bg-gradient-to-b from-[#6e501b] via-[#473310] to-[#291d08] border border-[#c7a14a] cursor-default'
              : m.claimable
                ? 'bg-gradient-to-b from-[#2b529e] via-[#1a346b] to-[#0f1f45] border border-[#6ca0eb] hover:border-[#ffe45e] cursor-pointer'
                : 'bg-gradient-to-b from-[#222427] via-[#18191c] to-[#111214] border border-white/10 opacity-65 cursor-default',
          ]"
        >
          <RewardBurst v-if="burstKey === m.rewardId" />
          <GameItemIcon
            :item="m.asset"
            :icon-url="m.icon"
            :alt="m.label"
            :size="24"
            :dimmed="!m.claimed && !m.claimable"
          >
            <template #fallback>
              <Award
                :size="18"
                :stroke-width="2"
                :class="m.claimed ? 'text-[#f3d47a]' : m.claimable ? 'text-[#ffe45e]' : 'text-neutral-400'"
              />
            </template>
          </GameItemIcon>
          <div class="min-w-0 flex-1">
            <div class="text-[10px] font-bold text-white truncate leading-tight [text-shadow:0_1px_1px_#000]">
              {{ m.label }}
            </div>
            <div class="text-[9px] text-slate-300 truncate leading-tight">
              {{ m.requirement }}
            </div>
          </div>
          <span
            v-if="m.claimed"
            class="size-4 rounded-full bg-emerald-600 border border-emerald-300 flex items-center justify-center text-white shrink-0"
          >
            <Check :size="10" :stroke-width="3" />
          </span>
        </button>
      </div>
    </div>

    <!-- Pie -->
    <div class="mt-2.5 pt-2 border-t border-white/10 text-center">
      <div class="text-[13px] font-bold text-[#ffe45e] [text-shadow:0_1px_1px_#000]">
        Días completados este mes: {{ earnedCount }} / 28
      </div>
    </div>

    <GameItemTooltip
      :visible="tooltip !== null"
      :x="tooltip?.x ?? 0"
      :y="tooltip?.y ?? 0"
      :item="tooltip?.item"
      :fallback-name="tooltip?.fallbackName"
      :quantity="tooltip?.quantity"
      :status="tooltip?.status"
      :requirement="tooltip?.requirement"
    />
  </div>
</template>