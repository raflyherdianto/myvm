import { defineStore } from 'pinia'
import { ref, watchEffect } from 'vue'

export type Look = 'light' | 'dark' | 'device'

export const usePrefs = defineStore('prefs', () => {
  const look = ref<Look>((localStorage.getItem('myvm.look') as Look | null) ?? 'light')
  const device = matchMedia('(prefers-color-scheme: dark)')
  const deviceDark = ref(device.matches)
  device.addEventListener('change', (e) => (deviceDark.value = e.matches))

  watchEffect(() => {
    const dark = look.value === 'dark' || (look.value === 'device' && deviceDark.value)
    document.documentElement.dataset.look = dark ? 'dark' : 'light'
    localStorage.setItem('myvm.look', look.value)
  })
  return { look }
})
