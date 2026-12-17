import '@testing-library/jest-dom/vitest'
import { cleanup } from '@testing-library/react'
import i18n from 'i18next'
import { afterEach, beforeAll } from 'vitest'
import '../i18n'

beforeAll(async () => {
  await i18n.changeLanguage('en')
})

afterEach(cleanup)

// Radix primitives expect these browser APIs, which jsdom does not provide.
globalThis.ResizeObserver ??= class {
  observe() {}
  unobserve() {}
  disconnect() {}
}
Element.prototype.hasPointerCapture ??= () => false
Element.prototype.scrollIntoView ??= () => {}
