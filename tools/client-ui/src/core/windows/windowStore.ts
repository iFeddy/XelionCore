import { defineStore } from 'pinia'
import type { WindowId } from './windowRegistry'

export interface OpenWindowState {
  id: WindowId
  title: string
  x: number
  y: number
  width: number
  zIndex: number
}

export const useWindowStore = defineStore('windows', {
  state: () => ({
    openWindows: [] as OpenWindowState[],
    nextZ: 100,
    devDockVisible: import.meta.env.DEV,
  }),

  actions: {
    open(id: WindowId, title: string, width = 460, x?: number, y?: number) {
      const existing = this.openWindows.find((w) => w.id === id)
      if (existing) {
        this.focus(id)
        return
      }
      const offset = this.openWindows.length * 28
      this.openWindows.push({
        id,
        title,
        width,
        x: x ?? 120 + offset,
        y: y ?? 80 + offset,
        zIndex: ++this.nextZ,
      })
    },

    toggle(id: WindowId, title: string, width = 460) {
      if (this.openWindows.some((w) => w.id === id)) {
        this.close(id)
      } else {
        this.open(id, title, width)
      }
    },

    close(id: WindowId) {
      this.openWindows = this.openWindows.filter((w) => w.id !== id)
    },

    closeTop() {
      if (this.openWindows.length === 0) return
      const top = [...this.openWindows].sort((a, b) => b.zIndex - a.zIndex)[0]
      if (top) this.close(top.id)
    },

    focus(id: WindowId) {
      const win = this.openWindows.find((w) => w.id === id)
      if (win) {
        win.zIndex = ++this.nextZ
      }
    },

    move(id: WindowId, x: number, y: number) {
      const win = this.openWindows.find((w) => w.id === id)
      if (win) {
        win.x = Math.max(0, x)
        win.y = Math.max(0, y)
      }
    },

    toggleDevDock() {
      this.devDockVisible = !this.devDockVisible
    },
  },
})
