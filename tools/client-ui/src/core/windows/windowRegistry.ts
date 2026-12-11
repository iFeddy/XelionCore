import { defineAsyncComponent, type Component } from 'vue'
import storeIcon from '../../assets/icons/store.png'
import attendIcon from '../../assets/icons/attend.png'

export type WindowId = 'demo' | 'shop' | 'pet' | 'attendance'

export interface WindowMeta {
  id: WindowId
  title: string
  defaultWidth: number
  image?: string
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
    image: storeIcon,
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
    defaultWidth: 560,
    component: defineAsyncComponent(() => import('../../features/attendance/AttendanceWindow.vue')),
    image: attendIcon,
  },
}
