import { xelion } from './xelion'

function isEditableElement(target: EventTarget | null): boolean {
  if (!(target instanceof HTMLElement)) return false
  const tag = target.tagName
  if (tag === 'INPUT' || tag === 'TEXTAREA' || tag === 'SELECT') return true
  if (target.isContentEditable) return true
  return false
}

let installed = false

export function installFocusBridge(): void {
  if (installed || typeof document === 'undefined') return
  installed = true

  document.addEventListener('focusin', (e) => {
    if (isEditableElement(e.target)) {
      xelion.setKeyboardFocus(true)
    }
  })

  document.addEventListener('focusout', () => {
    setTimeout(() => {
      const active = document.activeElement
      xelion.setKeyboardFocus(isEditableElement(active))
    }, 0)
  })

  // When user clicks on transparent game world, blur any active Vue input
  xelion.on('ui:blur', () => {
    if (document.activeElement instanceof HTMLElement) {
      document.activeElement.blur()
    }
    xelion.setKeyboardFocus(false)
  })
}
