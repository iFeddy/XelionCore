<script setup lang="ts">
import { computed } from 'vue'
import { Gift } from 'lucide-vue-next'
import type { DayReward } from './types'
import RewardBurst from './RewardBurst.vue'

const props = defineProps<{
  item: DayReward
  bursting?: boolean
}>()

const emit = defineEmits<{
  claim: [item: DayReward]
}>()

const isWeeklyBonus = computed(() => props.item.day % 7 === 0)
const isMissed = computed(() => !props.item.claimed && !props.item.claimable && Boolean(props.item.missed))

const slotClasses = computed(() => {
  if (props.item.claimed) {
    return 'bg-gradient-to-b from-[#6e501b] via-[#473310] to-[#291d08] border border-[#c7a14a] shadow-[inset_0_1px_0_rgba(243,212,122,0.35)] cursor-default'
  }
  if (props.item.claimable) {
    return 'bg-gradient-to-b from-[#2b529e] via-[#1a346b] to-[#0f1f45] border border-[#6ca0eb] shadow-[inset_0_1px_0_rgba(147,197,253,0.4)] hover:from-[#3b6fd4] hover:via-[#244996] hover:to-[#152c61] hover:border-[#ffe45e] cursor-pointer'
  }
  if (isMissed.value) {
    return 'bg-gradient-to-b from-[#5c1919] via-[#3b1010] to-[#240909] border border-[#b91c1c]/80 hover:border-[#ef4444] cursor-default'
  }
  return 'bg-gradient-to-b from-[#222427] via-[#18191c] to-[#111214] border border-white/10 hover:border-white/30 hover:from-[#2a2d31] hover:via-[#1e2024] hover:to-[#15171a] cursor-default'
})

const iconColorClass = computed(() => {
  if (props.item.claimed) return 'text-[#f3d47a]'
  if (props.item.claimable) return isWeeklyBonus.value ? 'text-[#ffe45e]' : 'text-slate-200'
  if (isMissed.value) return 'text-red-300/75'
  return isWeeklyBonus.value ? 'text-[#8c7b38]' : 'text-neutral-500'
})

const labelColorClass = computed(() => {
  if (props.item.claimed || props.item.claimable) return 'text-[#ffe45e]'
  if (isMissed.value) return 'text-red-300/85'
  return 'text-neutral-500'
})

function handleClick() {
  if (props.item.claimed || !props.item.claimable) return
  emit('claim', props.item)
}
</script>

<template>
  <button type="button" @click="handleClick"
    class="relative aspect-square rounded-lg p-1.5 flex flex-col items-center justify-between"
    :class="[bursting ? 'z-30' : '', slotClasses]">
    <RewardBurst v-if="bursting" />

    <!-- Zona superior: ícono de ítem / cofre -->
    <div class="flex-1 w-full flex items-center justify-center relative">
      <img v-if="item.icon" :src="item.icon" :alt="item.reward" class="w-8 h-8 object-contain"
        :class="!item.claimed && !item.claimable ? 'opacity-45' : ''" />
      <Gift v-else :size="24" :stroke-width="1.8" :class="iconColorClass" />

      <!-- Tilde verde (reclamado) -->
      <svg v-if="item.claimed" class="absolute -top-2.5 -right-2.5 size-5" viewBox="0 0 20 20" fill="none">
        <circle cx="10" cy="10" r="8.5" fill="#059669" stroke="#6ee7b7" stroke-width="1.3" />
        <path d="M6.2 10.3L8.8 12.9L14 7.3" stroke="#ffffff" stroke-width="2.2" stroke-linecap="round"
          stroke-linejoin="round" />
      </svg>

      <!-- Cruz roja (día pasado sin reclamar) -->
      <svg v-else-if="isMissed" class="absolute -top-2.5 -right-2.5 size-5" viewBox="0 0 20 20" fill="none">
        <circle cx="10" cy="10" r="8.5" fill="#b91c1c" stroke="#fca5a5" stroke-width="1.3" />
        <path d="M7 7L13 13M13 7L7 13" stroke="#ffffff" stroke-width="2.2" stroke-linecap="round" />
      </svg>
    </div>

    <!-- Pie de casilla: día / fecha -->
    <span class="text-[10px] font-bold leading-none tracking-tight [text-shadow:0_1px_1px_#000]"
      :class="labelColorClass">
      {{ item.label }}
    </span>
  </button>
</template>