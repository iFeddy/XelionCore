<script setup lang="ts">
import { onMounted, onUnmounted, ref } from 'vue'
import { xelion } from '../../core/bridge/xelion'
import XelionButton from '../../shared/components/XelionButton.vue'
import XelionBadge from '../../shared/components/XelionBadge.vue'

interface PetEntry {
  id: number
  name: string
  level: number
  bonus: string
}

const pets: PetEntry[] = [
  { id: 1, name: 'Mini Helga', level: 12, bonus: '+5% Crit / Auto-Loot' },
  { id: 2, name: 'Slime Dorado', level: 8, bonus: '+10% Drop Rate' },
  { id: 3, name: 'Fénix Bebé', level: 15, bonus: '+300 Max HP' },
]

const activePetId = ref<number | null>(null)
const statusText = ref('Ninguna mascota invocada')

function summon(pet: PetEntry) {
  activePetId.value = pet.id
  xelion.send('pet:summon', { petId: pet.id, name: pet.name })
}

let offStatus: (() => void) | null = null
onMounted(() => {
  offStatus = xelion.on<{ state?: string }>('pet:status', (res) => {
    statusText.value = `Estado: ${res?.state ?? 'ok'}`
  })
})
onUnmounted(() => offStatus?.())
</script>

<template>
  <div class="space-y-3 text-xs">
    <div class="flex items-center justify-between text-slate-300">
      <span>Compañeros disponibles</span>
      <XelionBadge tone="green">{{ statusText }}</XelionBadge>
    </div>

    <div class="space-y-2">
      <div
        v-for="pet in pets"
        :key="pet.id"
        class="flex items-center justify-between p-2.5 rounded border bg-slate-900/80"
        :class="activePetId === pet.id ? 'border-amber-400/70' : 'border-slate-700/80'"
      >
        <div>
          <div class="font-semibold text-slate-100">
            {{ pet.name }} <span class="text-slate-400 font-normal">Lv.{{ pet.level }}</span>
          </div>
          <div class="text-[11px] text-amber-300/90">{{ pet.bonus }}</div>
        </div>
        <XelionButton
          :variant="activePetId === pet.id ? 'secondary' : 'primary'"
          @click="summon(pet)"
        >
          {{ activePetId === pet.id ? 'Activa' : 'Invocar' }}
        </XelionButton>
      </div>
    </div>
  </div>
</template>
