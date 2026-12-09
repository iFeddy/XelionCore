<script setup lang="ts">
import { onMounted, onUnmounted, ref } from 'vue'
import { xelion } from '../../core/bridge/xelion'
import XelionButton from '../../shared/components/XelionButton.vue'
import XelionBadge from '../../shared/components/XelionBadge.vue'

interface DayReward {
  day: number
  reward: string
  claimed: boolean
}

const days = ref<DayReward[]>([
  { day: 1, reward: 'Poción HP x20', claimed: false },
  { day: 2, reward: '100,000 Cobre', claimed: false },
  { day: 3, reward: 'Scroll EXP x2', claimed: false },
  { day: 4, reward: 'Piedra Mejora T3', claimed: false },
  { day: 5, reward: 'Título Semanal', claimed: false },
  { day: 6, reward: 'Cofre Aleatorio', claimed: false },
  { day: 7, reward: '500 Xelion Coins', claimed: false },
])

function claim(dayNum: number) {
  xelion.send('attendance:claim', { day: dayNum })
}

let offClaim: (() => void) | null = null
onMounted(() => {
  offClaim = xelion.on<{ day?: number }>('attendance:claimed', (res) => {
    const found = days.value.find((d) => d.day === (res?.day ?? 1))
    if (found) found.claimed = true
  })
})
onUnmounted(() => offClaim?.())
</script>

<template>
  <div class="space-y-3 text-xs">
    <div class="flex items-center justify-between">
      <span class="text-slate-300">Recompensas por conexión diaria</span>
      <XelionBadge tone="gold">Semana 1</XelionBadge>
    </div>

    <div class="grid grid-cols-4 gap-2">
      <div
        v-for="d in days"
        :key="d.day"
        class="p-2 rounded border flex flex-col justify-between gap-2 text-center"
        :class="
          d.claimed
            ? 'border-emerald-500/50 bg-emerald-950/30'
            : 'border-slate-700/80 bg-slate-900/80'
        "
      >
        <div class="text-[11px] font-bold text-amber-300">Día {{ d.day }}</div>
        <div class="text-[11px] text-slate-200 leading-tight">{{ d.reward }}</div>
        <XelionButton
          :variant="d.claimed ? 'secondary' : 'primary'"
          :disabled="d.claimed"
          @click="claim(d.day)"
        >
          {{ d.claimed ? 'Reclamado' : 'Reclamar' }}
        </XelionButton>
      </div>
    </div>
  </div>
</template>
