import type { Component } from 'vue'
import storeIcon from '../../assets/icons/store.png'
import attendIcon from '../../assets/icons/attend.png'
import monsterpediaIcon from '../../assets/icons/monsterpedia.png'
import petIcon from '../../assets/icons/pet.png'
import DemoWindow from '../../features/demo/DemoWindow.vue'
import ShopWindow from '../../features/shop/ShopWindow.vue'
import PetWindow from '../../features/pet/PetWindow.vue'
import AttendanceWindow from '../../features/attendance/AttendanceWindow.vue'
import CharSelectInfoPanel from '../../features/charselect/CharSelectInfoPanel.vue'
import MonsterpediaWindow from '../../features/monsterpedia/MonsterpediaWindow.vue'

export type WindowId = 'demo' | 'shop' | 'pet' | 'attendance' | 'charselect' | 'monsterpedia'

export interface WindowMeta {
  id: WindowId
  title: string
  defaultWidth: number
  image?: string
  showHelp?: boolean
  fullscreen?: boolean
  component: Component
}

export const WINDOW_REGISTRY: Record<WindowId, WindowMeta> = {
  demo: {
    id: 'demo',
    title: 'Xelion UI — Demo & IPC',
    defaultWidth: 440,
    showHelp: false,
    component: DemoWindow,
  },
  shop: {
    id: 'shop',
    title: 'Item Mall',
    defaultWidth: 560,
    image: storeIcon,
    showHelp: false,
    fullscreen: true,
    component: ShopWindow,
  },
  pet: {
    id: 'pet',
    title: 'Mascotas',
    defaultWidth: 500,
    image: petIcon,
    showHelp: false,
    component: PetWindow,
  },
  attendance: {
    id: 'attendance',
    title: 'Asistencia Diaria',
    defaultWidth: 560,
    image: attendIcon,
    showHelp: false,
    component: AttendanceWindow,
  },
  charselect: {
    id: 'charselect',
    title: 'Información del Personaje',
    defaultWidth: 300,
    showHelp: false,
    component: CharSelectInfoPanel,
  },
  monsterpedia: {
    id: 'monsterpedia',
    title: 'Monstruopedia',
    defaultWidth: 560,
    image: monsterpediaIcon,
    showHelp: false,
    component: MonsterpediaWindow,
  },
}
