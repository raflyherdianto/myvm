import { createI18n } from 'vue-i18n'
import en from './en'
import id from './id'

export type Locale = 'en' | 'id'
export const locales: [Locale, string][] = [['en', 'English'], ['id', 'Bahasa Indonesia']]
const STORAGE = 'myvm.locale'

function initialLocale(): Locale {
  const saved = localStorage.getItem(STORAGE)
  if (saved === 'en' || saved === 'id') return saved
  return navigator.language.toLowerCase().startsWith('id') ? 'id' : 'en'
}

export const i18n = createI18n({ legacy: false, locale: initialLocale(), fallbackLocale: 'en', messages: { en, id } })
document.documentElement.lang = i18n.global.locale.value

export function setLocale(locale: Locale) {
  i18n.global.locale.value = locale
  localStorage.setItem(STORAGE, locale)
  document.documentElement.lang = locale
}
