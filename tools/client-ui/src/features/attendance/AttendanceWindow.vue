<script setup lang="ts">
import { computed, onMounted, onUnmounted, ref } from 'vue'
import { xelion } from '../../core/bridge/xelion'
import type { DayReward } from './types'
import AttendanceDaySlot from './AttendanceDaySlot.vue'

const MONTHS_SHORT = ['Ene', 'Feb', 'Mar', 'Abr', 'May', 'Jun', 'Jul', 'Ago', 'Sep', 'Oct', 'Nov', 'Dic']

const now = new Date()
const today = now.getDate()
const totalDaysInMonth = new Date(now.getFullYear(), now.getMonth() + 1, 0).getDate()
const monthTag = MONTHS_SHORT[now.getMonth()]

const days = ref<DayReward[]>(
  Array.from({ length: totalDaysInMonth }, (_, idx) => {
    const day = idx + 1
    const isWeeklyBonus = day % 7 === 0
    return {
      day,
      label: `${day} ${monthTag}`,
      reward: isWeeklyBonus ? `Cofre Semanal #${day / 7}` : `Recompensa ${day} ${monthTag}`,
      claimed: false,
      claimable: day === today,
      missed: day < today,
    }
  })
)

const claimedCount = computed(() => days.value.filter((d) => d.claimed).length)
const burstDay = ref<number | null>(null)
let burstTimer: ReturnType<typeof setTimeout> | null = null
let lastClickedDay = today

function triggerBurst(day: number) {
  if (burstTimer) clearTimeout(burstTimer)
  burstDay.value = day
  burstTimer = setTimeout(() => {
    burstDay.value = null
    burstTimer = null
  }, 750)
}

function onClaim(item: DayReward) {
  lastClickedDay = item.day
  xelion.send('attendance:claim', { day: item.day })
}

let offClaim: (() => void) | null = null
onMounted(() => {
  offClaim = xelion.on<{ ok?: boolean; day?: number }>('attendance:claimed', (res) => {
    if (res && res.ok === false) return

    const targetDay = res?.day ?? lastClickedDay
    const found = days.value.find((d) => d.day === targetDay)
    if (found) {
      found.claimed = true
      found.claimable = false
      found.missed = false
      triggerBurst(targetDay)
    }
  })
})

onUnmounted(() => {
  offClaim?.()
  if (burstTimer) clearTimeout(burstTimer)
})
</script>

<template>
  <div class="select-none">
    <div class="text-sm text-right pb-3 font-bold text-white [text-shadow:0_1px_1px_#000]">
      Información de Asistencia Diaria
      <p class="text-[10px] font-light text-slate-200 [text-shadow:0_1px_1px_#000]">
        Conectate todos los días para recibir una recompensa diaria y completá la semana para un premio extra.
      </p>
    </div>

    <div class="grid grid-cols-7 gap-1.5">
      <AttendanceDaySlot v-for="d in days" :key="d.day" :item="d" :bursting="burstDay === d.day" @claim="onClaim" />
    </div>

    <div class="mt-4 pt-2 border-t border-white/10 text-center space-y-1">
      <div class="text-[15px] text-[#ffe45e] [text-shadow:0_1px_1px_#000]">
        Días de asistencia: {{ claimedCount }} / {{ days.length }}
      </div>
    </div>
  </div>
</template>