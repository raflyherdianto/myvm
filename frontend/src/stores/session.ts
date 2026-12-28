import { defineStore } from 'pinia'
import { ref } from 'vue'
import { api } from '#api'
import { Refused } from '@/api/api'

export const useSession = defineStore('session', () => {
  const state = ref<'unknown' | 'in' | 'out' | 'unreachable'>('unknown')
  /** Set while this network may not log in. Without a time it lasts until an admin ends it. */
  const block = ref<{ until: number | null } | null>(null)

  async function check() {
    try {
      state.value = (await api.session()) ? 'in' : 'out'
      block.value = null
    } catch (e) {
      const blocked = e instanceof Refused && e.why === 'blocked'
      if (blocked) block.value = { until: e.until }
      state.value = blocked ? 'out' : 'unreachable'
    }
  }
  async function logout() {
    try {
      await api.logout()
      state.value = 'out'
    } catch {
      await check() // the login may still be valid, so do not pretend that it ended
    }
  }
  return { state, block, check, logout }
})
