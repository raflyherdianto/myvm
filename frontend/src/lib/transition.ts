import { nextTick } from 'vue'

/** Moves a key tag between its hook in the rail and the page header. */
export function withTagTransition(change: () => void) {
  const still = matchMedia('(prefers-reduced-motion: reduce)').matches
  if (still || !document.startViewTransition || document.hidden) {
    change()
    return
  }
  const moving = document.startViewTransition(async () => {
    change()
    await nextTick()
  })
  // A second tag moving at the same time skips this animation; the change itself still happened.
  moving.ready.catch(() => {})
}
