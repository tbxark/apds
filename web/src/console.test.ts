import { beforeAll, describe, expect, it } from 'vitest'
import {
  errorMessage, formatVersion, platformName, platforms, uploadTarget, validatePackageFile,
} from './console'

beforeAll(() => {
  Object.assign(window, { __APDS_DEV_PROXY_ORIGIN__: '' })
})

describe('formatVersion', () => {
  it('shows a dash without a version', () => {
    expect(formatVersion()).toBe('—')
  })
  it('appends the build number when there is one', () => {
    expect(formatVersion('1.2.3', '42')).toBe('v1.2.3 (42)')
    expect(formatVersion('1.2.3')).toBe('v1.2.3')
  })
})

describe('platformName', () => {
  it('names the two platforms', () => {
    expect(platformName(platforms.ios)).toBe('iOS')
    expect(platformName(platforms.android)).toBe('Android')
  })
})

describe('validatePackageFile', () => {
  it('accepts ipa and apk files case-insensitively', () => {
    expect(validatePackageFile(new File(['x'], 'App.IPA'))).toBeNull()
    expect(validatePackageFile(new File(['x'], 'app.apk'))).toBeNull()
  })
  it('rejects a missing file, other extensions and empty files', () => {
    expect(validatePackageFile(undefined)).not.toBeNull()
    expect(validatePackageFile(new File(['x'], 'app.zip'))).not.toBeNull()
    expect(validatePackageFile(new File([], 'app.ipa'))).not.toBeNull()
  })
})

describe('uploadTarget', () => {
  it('keeps the origin and key of an upload URL', () => {
    expect(uploadTarget('https://apps.example.com/uploads/abc_123-X').url).toBe('https://apps.example.com/uploads/abc_123-X')
    expect(uploadTarget('https://example.com/apds/uploads/key').url).toBe('https://example.com/apds/uploads/key')
  })
  it.each([
    ['not an upload path', 'https://apps.example.com/files/key'],
    ['embedded credentials', 'https://user:pass@apps.example.com/uploads/key'],
    ['a query string', 'https://apps.example.com/uploads/key?x=1'],
    ['a fragment', 'https://apps.example.com/uploads/key#x'],
    ['a non-http scheme', 'ftp://apps.example.com/uploads/key'],
  ])('rejects %s', (_, value) => {
    expect(() => uploadTarget(value)).toThrow()
  })
})

describe('errorMessage', () => {
  it('prefers the server message of a failed response', () => {
    const response = Object.assign(new Response(null, { status: 429 }), { error: { message: 'Too many uploads' } })
    expect(errorMessage(response)).toBe('Too many uploads')
  })
  it('falls back to the status when the server sent no message', () => {
    expect(errorMessage(new Response(null, { status: 502 }))).toContain('502')
  })
  it('uses the message of an Error and a generic text otherwise', () => {
    expect(errorMessage(new Error('boom'))).toBe('boom')
    expect(errorMessage('x')).not.toBe('')
  })
})
