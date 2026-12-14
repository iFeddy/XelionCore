<script setup lang="ts">
import { computed } from 'vue'
import { Clock } from 'lucide-vue-next'
import type { DayReward } from './types'
import RewardBurst from './RewardBurst.vue'
import GameItemIcon from '../../shared/components/GameItemIcon.vue'

const props = defineProps<{
  item: DayReward
  bursting?: boolean
}>()

const emit = defineEmits<{
  claim: [item: DayReward]
  hoverStart: [item: DayReward, ev: MouseEvent]
  hoverMove: [ev: MouseEvent]
  hoverEnd: []
}>()

const isWeeklyBonus = computed(() => props.item.day % 7 === 0)

const slotClasses = computed(() => {
  if (props.item.claimed) {
    return 'bg-gradient-to-b from-[#6e501b] via-[#473310] to-[#291d08] border border-[#c7a14a] shadow-[inset_0_1px_0_rgba(243,212,122,0.35)] cursor-default'
  }
  if (props.item.claimable) {
    return 'bg-gradient-to-b from-[#2b529e] via-[#1a346b] to-[#0f1f45] border border-[#6ca0eb] shadow-[inset_0_1px_0_rgba(147,197,253,0.45)] hover:from-[#3b6fd4] hover:via-[#244996] hover:to-[#152c61] hover:border-[#ffe45e] cursor-pointer'
  }
  if (props.item.todayPending) {
    return 'bg-gradient-to-b from-[#1f3b4d] via-[#142733] to-[#0c1820] border border-cyan-400/60 cursor-default'
  }
  if (props.item.missed) {
    return 'bg-gradient-to-b from-[#5c1919] via-[#3b1010] to-[#240909] border border-[#b91c1c]/80 cursor-default'
  }
  return 'bg-gradient-to-b from-[#222427] via-[#18191c] to-[#111214] border border-white/10 cursor-default'
})

const iconColorClass = computed(() => {
  if (props.item.claimed) return 'text-[#f3d47a]'
  if (props.item.claimable) return isWeeklyBonus.value ? 'text-[#ffe45e]' : 'text-slate-100'
  if (props.item.todayPending) return 'text-cyan-300'
  if (props.item.missed) return 'text-red-300/75'
  return isWeeklyBonus.value ? 'text-[#8c7b38]' : 'text-neutral-500'
})

const labelColorClass = computed(() => {
  if (props.item.claimed || props.item.claimable) return 'text-[#ffe45e]'
  if (props.item.todayPending) return 'text-cyan-300'
  if (props.item.missed) return 'text-red-300/85'
  return 'text-neutral-500'
})

function handleClick() {
  if (props.item.claimed || !props.item.claimable) return
  emit('claim', props.item)
}
</script>

<template>
  <button
    type="button"
    @click="handleClick"
    @mouseenter="emit('hoverStart', item, $event)"
    @mousemove="emit('hoverMove', $event)"
    @mouseleave="emit('hoverEnd')"
    class="relative aspect-square rounded-lg p-1.5 flex flex-col items-center justify-between transition-colors"
    :class="[bursting ? 'z-30' : '', slotClasses]"
  >
    <RewardBurst v-if="bursting" />

    <div class="flex-1 w-full flex items-center justify-center relative">
      <GameItemIcon
        :item="item.asset"
        :icon-url="item.icon"
        :alt="item.reward"
        :size="28"
        :dimmed="!item.claimed && !item.claimable && !item.todayPending"
        :fallback-class="iconColorClass"
      />

      <span
        v-if="item.quantity > 1"
        class="absolute bottom-0 right-0.5 text-[9px] font-bold text-white leading-none [text-shadow:0_1px_2px_#000]"
      >
        x{{ item.quantity }}
      </span>

      <!-- Tilde verde (reclamado) -->
      <svg v-if="item.claimed" class="absolute -top-2 -right-2 size-4" viewBox="0 0 20 20" fill="none">
        <circle cx="10" cy="10" r="8.5" fill="#059669" stroke="#6ee7b7" stroke-width="1.3" />
        <path d="M6.2 10.3L8.8 12.9L14 7.3" stroke="#ffffff" stroke-width="2.2" stroke-linecap="round" stroke-linejoin="round" />
      </svg>

      <!-- Reloj (hoy en progreso) -->
      <span
        v-else-if="item.todayPending"
        class="absolute -top-1.5 -right-1.5 size-4 rounded-full bg-cyan-950 border border-cyan-400 flex items-center justify-center text-cyan-300"
      >
        <Clock :size="10" :stroke-width="2.4" />
      </span>

      <!-- Cruz roja (día pasado sin completar 30 min) -->
      <svg v-else-if="item.missed" class="absolute -top-2 -right-2 size-4" viewBox="0 0 20 20" fill="none">
        <circle cx="10" cy="10" r="8.5" fill="#b91c1c" stroke="#fca5a5" stroke-width="1.3" />
        <path d="M7 7L13 13M13 7L7 13" stroke="#ffffff" stroke-width="2.2" stroke-linecap="round" />
      </svg>
    </div>

    <span
      class="text-[10px] font-bold leading-none tracking-tight [text-shadow:0_1px_1px_#000]"
      :class="labelColorClass"
    >
      {{ item.label }}
    </span>
  </button>
</template>