import { onBeforeUnmount, ref, shallowRef, watch } from 'vue'
import { api } from '#api'
import type { LogLine } from '@/api/types'

const KEEP = 1000
const RETRY = 3000

/** Follows the log that wanted() names, and stops when it returns null or the page closes. */
export function useLog(wanted: () => { vm: string; name: string; run: number } | null) {
  const lines = shallowRef<LogLine[]>([])
  const skipped = ref(0)
  const state = ref<'loading' | 'open' | 'ended' | 'refused'>('loading')
  let stop: (() => void) | null = null
  let again = 0

  function close() {
    stop?.()
    stop = null
    clearTimeout(again)
  }
  function open() {
    close()
    const w = wanted()
    if (!w) return
    // Until the first line arrives, keep showing what was there before the reconnect.
    let fresh = true
    let answered = false
    stop = api.log(w.vm, w.name, {
      lines(more, missed) {
        answered = true
        state.value = 'open'
        if (!more.length && !missed) return
        lines.value = [...(fresh ? [] : lines.value), ...more].slice(-KEEP)
        skipped.value = (fresh ? 0 : skipped.value) + missed
        fresh = false
      },
      end() {
        state.value = answered ? 'ended' : 'refused'
        again = window.setTimeout(open, RETRY)
      },
    })
  }
  watch(() => JSON.stringify(wanted()), open, { immediate: true })
  onBeforeUnmount(close)
  return { lines, skipped, state }
}
