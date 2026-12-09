import { defineAsyncComponent, type Component } from 'vue'

export type WindowId = 'demo' | 'shop' | 'pet' | 'attendance'

export interface WindowMeta {
  id: WindowId
  title: string
  defaultWidth: number
  component: Component
}

export const WINDOW_REGISTRY: Record<WindowId, WindowMeta> = {
  demo: {
    id: 'demo',
    title: 'Xelion UI — Demo & IPC',
    defaultWidth: 440,
    component: defineAsyncComponent(() => import('../../features/demo/DemoWindow.vue')),
  },
  shop: {
    id: 'shop',
    title: 'Item Mall',
    defaultWidth: 560,
    component: defineAsyncComponent(() => import('../../features/shop/ShopWindow.vue')),
  },
  pet: {
    id: 'pet',
    title: 'Mascotas',
    defaultWidth: 460,
    component: defineAsyncComponent(() => import('../../features/pet/PetWindow.vue')),
  },
  attendance: {
    id: 'attendance',
    title: 'Asistencia Diaria',
    defaultWidth: 520,
    component: defineAsyncComponent(() => import('../../features/attendance/AttendanceWindow.vue')),
  },
}
