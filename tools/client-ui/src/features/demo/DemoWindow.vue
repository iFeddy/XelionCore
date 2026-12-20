<script setup lang="ts">
import { onMounted, onUnmounted, ref } from 'vue'
import { xelion } from '../../core/bridge/xelion'
import XelionButton from '../../shared/components/XelionButton.vue'
import XelionBadge from '../../shared/components/XelionBadge.vue'

const query = ref('')
const lastReply = ref<string>('Sin respuesta aún')
let offPong: (() => void) | null = null

function sendPing() {
  xelion.send('ui:ping', { text: query.value || 'hola desde Vue 3' })
}

onMounted(() => {
  offPong = xelion.on('game:pong', (payload) => {
    lastReply.value = JSON.stringify(payload)
  })
})

onUnmounted(() => {
  offPong?.()
})
</script>

<template>
  <div class="space-y-3 text-xs">
    <div class="flex items-center justify-between">
      <span class="text-slate-300">Estado del entorno:</span>
      <XelionBadge :tone="xelion.isNative ? 'green' : 'blue'">
        {{ xelion.isNative ? 'Ultralight 2.0 Nativo' : 'Navegador (Mock)' }}
      </XelionBadge>
    </div>

    <div class="space-y-1">
      <label class="block text-slate-400">Prueba de foco de teclado (escribir aquí no mueve al personaje):</label>
      <input
        v-model="query"
        type="text"
        placeholder="Escribí I, Espacio, WASD..."
        class="w-full px-2.5 py-1.5 rounded bg-slate-900 border border-slate-700 focus:border-amber-400 focus:outline-none text-slate-100"
      />
    </div>

    <div class="flex items-center gap-2">
      <XelionButton @click="sendPing">Enviar ui:ping al Cliente</XelionButton>
      <XelionButton variant="secondary" @click="query = ''">Limpiar</XelionButton>
    </div>

    <div class="p-2 rounded bg-slate-950/80 border border-slate-800 font-mono text-[11px] text-emerald-300 break-all">
      {{ lastReply }}
    </div>
  </div>
</template>
