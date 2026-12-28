import { defineStore } from 'pinia'
import { ref, watchEffect } from 'vue'

export type Look = 'light' | 'dark' | 'device'

export const usePrefs = defineStore('prefs', () => {
  const look = ref<Look>((localStorage.getItem('myvm.look') as Look | null) ?? 'light')
  /** Commands on the page start with sudo, for a user who may not use Docker. */
  const sudo = ref(localStorage.getItem('myvm.sudo') === 'yes')
  watchEffect(() => localStorage.setItem('myvm.sudo', sudo.value ? 'yes' : 'no'))
  const device = matchMedia('(prefers-color-scheme: dark)')
  const deviceDark = ref(device.matches)
  device.addEventListener('change', (e) => (deviceDark.value = e.matches))

  watchEffect(() => {
    const dark = look.value === 'dark' || (look.value === 'device' && deviceDark.value)
    document.documentElement.dataset.look = dark ? 'dark' : 'light'
    localStorage.setItem('myvm.look', look.value)
  })
  return { look, sudo }
})
