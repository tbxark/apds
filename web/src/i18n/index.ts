import i18n from 'i18next'
import LanguageDetector from 'i18next-browser-languagedetector'
import { initReactI18next } from 'react-i18next'
import en from './locales/en'
import zh from './locales/zh'

export const languages = { zh: '中文', en: 'English' } as const
export type Language = keyof typeof languages

const htmlLang: Record<Language, string> = { zh: 'zh-CN', en: 'en' }

function syncDocument() {
  const lang = i18n.resolvedLanguage as Language | undefined
  document.documentElement.lang = htmlLang[lang ?? 'en']
  document.title = i18n.t('app.title')
}

void i18n
  .use(LanguageDetector)
  .use(initReactI18next)
  .init({
    resources: { zh: { translation: zh }, en: { translation: en } },
    supportedLngs: Object.keys(languages),
    nonExplicitSupportedLngs: true,
    load: 'languageOnly',
    fallbackLng: 'en',
    initAsync: false,
    interpolation: { escapeValue: false },
    detection: {
      order: ['localStorage', 'navigator'],
      lookupLocalStorage: 'language',
      caches: ['localStorage'],
    },
  })

syncDocument()
i18n.on('languageChanged', syncDocument)

export default i18n
