import i18n, { t } from 'i18next'
import { useEffect, useState } from 'react'
import { Distributionv1Platform } from './api/swagger/Api'
import type {
  Api, Distributionv1Build, Distributionv1Project, Distributionv1UploadProject, FileserverUploadResult, HttpzErrorResponse,
} from './api/swagger/Api'

export type Project = Distributionv1Project & { id: string }

export const platforms = {
  ios: Distributionv1Platform.PlatformPLATFORMIOS,
  android: Distributionv1Platform.PlatformPLATFORMANDROID,
}
export const pageSize = 20

// Bounds mirror the validation rules in proto/distribution/v1/*.proto.
// keep_latest is 1..1000 and max_builds is 0..1000, so one ceiling serves both.
export const maxKeepLatest = 1000
export const passwordMaxLength = 128
// The proto has no minimum; 8 is the console's own policy for download passwords.
export const passwordMinLength = 8

export function platformName(platform?: Distributionv1Platform) {
  return platform === platforms.ios ? 'iOS' : 'Android'
}

export function validatePackageFile(file?: File): string | null {
  if (!file) return t('validate.chooseFile')
  const lower = file.name.toLowerCase()
  if (!lower.endsWith('.ipa') && !lower.endsWith('.apk')) {
    return t('validate.unsupported')
  }
  if (!file.size) {
    return t('validate.empty')
  }
  return null
}

export function formatVersion(version?: string, buildNumber?: string) {
  if (!version) return '—'
  return buildNumber ? `v${version} (${buildNumber})` : `v${version}`
}

// Codes whose server message carries the specific cause after a fixed English
// prefix, such as the receiver's reply to a webhook test; the console shows its
// own words followed by the cause.
const detailedErrorCodes = new Map([[3005, /^webhook delivery failed:?\s*/i]])

// serverErrorMessage words an API error in the console's language when its code
// is known, and otherwise shows the server's message.
const apiErrorKeys = {
  1001: 'apiError.c1001', 1002: 'apiError.c1002', 1003: 'apiError.c1003', 1004: 'apiError.c1004',
  2001: 'apiError.c2001', 2002: 'apiError.c2002', 2003: 'apiError.c2003', 2004: 'apiError.c2004', 2005: 'apiError.c2005',
  2006: 'apiError.c2006', 2007: 'apiError.c2007', 2008: 'apiError.c2008', 2009: 'apiError.c2009',
  3001: 'apiError.c3001', 3002: 'apiError.c3002', 3003: 'apiError.c3003', 3004: 'apiError.c3004', 3005: 'apiError.c3005',
  4001: 'apiError.c4001',
} as const

export function serverErrorMessage(body: Pick<HttpzErrorResponse, 'code' | 'message'> | null | undefined): string {
  const key = body?.code ? apiErrorKeys[body.code as keyof typeof apiErrorKeys] : undefined
  if (!body || !key) return body?.message || ''
  const text = t(key)
  const prefix = detailedErrorCodes.get(body.code ?? 0)
  const detail = prefix && body.message?.replace(prefix, '')
  return detail ? t('apiError.withDetail', { text, detail }) : text
}

export function errorMessage(error: unknown) {
  if (error instanceof Response) {
    return serverErrorMessage((error as Response & { error?: HttpzErrorResponse }).error) || t('error.requestFailedStatus', { status: error.status })
  }
  return error instanceof Error ? error.message : t('error.requestFailed')
}

export async function authRequest(path: string, init?: RequestInit) {
  const response = await fetch(`/auth/${path}`, { redirect: 'error', ...init })
  if (response.ok) return
  if (response.status === 401 && path === 'login') throw new Error(t('auth.invalidCredentials'))
  const error = await response.json().catch(() => null) as HttpzErrorResponse | null
  throw Object.assign(response, { error })
}

declare const __APDS_DEV_PROXY_ORIGIN__: string

export function uploadTarget(value: string) {
  const url = new URL(value)
  const match = /^(.*)\/uploads\/([A-Za-z0-9_-]+)$/.exec(url.pathname)
  if (!match || !/^https?:$/.test(url.protocol) || url.username || url.password || url.search || url.hash) {
    throw new Error(t('upload.invalidTarget'))
  }
  const useProxy = url.origin === __APDS_DEV_PROXY_ORIGIN__ && match[1] === ''
  return { url: `${useProxy ? window.location.origin : url.origin}${match[1]}/uploads/${match[2]}` }
}

export interface UploadProgress {
  loaded: number
  total: number
  percent: number
  bytesPerSecond: number
}

export function uploadFileWithProgress(
  targetUrl: string,
  file: File,
  onProgress: (progress: UploadProgress) => void,
  signal?: AbortSignal,
): Promise<FileserverUploadResult> {
  return new Promise((resolve, reject) => {
    const xhr = new XMLHttpRequest()
    const startedAt = performance.now()
    let aborted = false

    const handleAbort = () => {
      aborted = true
      xhr.abort()
    }
    if (signal?.aborted) {
      reject(new DOMException(t('upload.cancelledByUser'), 'AbortError'))
      return
    }
    signal?.addEventListener('abort', handleAbort, { once: true })

    xhr.open('PUT', targetUrl, true)
    xhr.setRequestHeader('Content-Type', 'application/octet-stream')

    xhr.upload.onprogress = event => {
      const total = event.lengthComputable && event.total > 0 ? event.total : file.size
      const loaded = Math.min(event.loaded, total)
      const elapsedSec = Math.max((performance.now() - startedAt) / 1000, 0.1)
      onProgress({
        loaded,
        total,
        percent: total > 0 ? Math.min(100, Math.round((loaded / total) * 100)) : 0,
        bytesPerSecond: loaded / elapsedSec,
      })
    }

    xhr.onload = () => {
      signal?.removeEventListener('abort', handleAbort)
      let parsed: { success?: boolean; data?: FileserverUploadResult; message?: string } | null = null
      try {
        parsed = JSON.parse(xhr.responseText) as { success?: boolean; data?: FileserverUploadResult; code?: number; message?: string }
      } catch {
        parsed = null
      }
      if (xhr.status >= 200 && xhr.status < 300 && parsed?.success && parsed.data) {
        onProgress({ loaded: file.size, total: file.size, percent: 100, bytesPerSecond: 0 })
        resolve(parsed.data)
        return
      }
      reject(new Error(serverErrorMessage(parsed) || t('upload.failedHttp', { status: xhr.status })))
    }

    xhr.onerror = () => {
      signal?.removeEventListener('abort', handleAbort)
      reject(new Error(t('upload.networkError')))
    }

    xhr.onabort = () => {
      signal?.removeEventListener('abort', handleAbort)
      reject(new DOMException(aborted ? t('upload.cancelledByUser') : t('upload.aborted'), 'AbortError'))
    }

    xhr.send(file)
  })
}

export interface PublishedResult {
  installUrl: string
  build?: Distributionv1Build
  project?: Distributionv1UploadProject
  projectCreated?: boolean
}

// Storage layout of a staged package, as issued by internal/biz/distribution (createStagedUpload).
function stagedKey(uploadId: string, fileName: string) {
  const ext = fileName.toLowerCase().endsWith('.ipa') ? '.ipa' : '.apk'
  return `builds/${uploadId}/app${ext}`
}

// Requests an upload grant, checks the size limit, PUTs the package and confirms the stored key.
// Returns the staged upload id. After `onGranted` fires the caller owns cleanup of the staged upload.
export async function stageUpload(
  client: Api<never>,
  file: File,
  options: {
    projectId?: string
    signal?: AbortSignal
    onGranted?: (uploadId: string) => void
    onStatus: (stage: string, progress?: UploadProgress) => void
  },
) {
  const { projectId, signal, onGranted, onStatus } = options
  onStatus(t('upload.stage.grant'))
  const grant = (await client.v1.buildsUploadsCreate(
    { file_name: file.name, project_id: projectId },
    { signal },
  )).data.data
  if (!grant?.upload_url || !grant.upload_id || grant.upload_method !== 'PUT') {
    throw new Error(t('upload.noGrant'))
  }
  const uploadId = grant.upload_id
  onGranted?.(uploadId)
  if (grant.max_bytes && file.size > grant.max_bytes) {
    throw new Error(t('upload.tooLarge', { size: fileSize(grant.max_bytes) }))
  }

  const target = uploadTarget(grant.upload_url)
  const stage = t('upload.stage.uploading')
  onStatus(stage, { loaded: 0, total: file.size, percent: 0, bytesPerSecond: 0 })
  const sent = await uploadFileWithProgress(target.url, file, progress => onStatus(stage, progress), signal)
  if (sent.key !== stagedKey(uploadId, file.name)) {
    throw new Error(t('upload.notConfirmed'))
  }
  return uploadId
}

export function fileSize(bytes: number) {
  if (!bytes) return '0 B'
  if (bytes >= 1024 ** 3) return `${(bytes / 1024 ** 3).toFixed(2)} GiB`
  if (bytes >= 1024 ** 2) return `${(bytes / 1024 ** 2).toFixed(1)} MiB`
  if (bytes >= 1024) return `${Math.ceil(bytes / 1024)} KiB`
  return `${bytes} B`
}

export function intlLocale() {
  return i18n.resolvedLanguage === 'zh' ? 'zh-CN' : 'en-US'
}

const dateFormats = new Map<string, Intl.DateTimeFormat>()
const relativeFormats = new Map<string, Intl.RelativeTimeFormat>()

export function formatDate(seconds?: number) {
  if (!seconds) return '—'
  const locale = intlLocale()
  let formatter = dateFormats.get(locale)
  if (!formatter) {
    formatter = new Intl.DateTimeFormat(locale, { dateStyle: 'medium', timeStyle: 'short' })
    dateFormats.set(locale, formatter)
  }
  return formatter.format(seconds * 1000)
}

export function formatRelative(seconds?: number) {
  if (!seconds) return '—'
  const diff = seconds - Math.floor(Date.now() / 1000)
  const abs = Math.abs(diff)
  if (abs < 60) return t('format.justNow')
  const locale = intlLocale()
  let relativeFormat = relativeFormats.get(locale)
  if (!relativeFormat) {
    relativeFormat = new Intl.RelativeTimeFormat(locale, { numeric: 'auto' })
    relativeFormats.set(locale, relativeFormat)
  }
  if (abs < 3600) return relativeFormat.format(Math.round(diff / 60), 'minute')
  if (abs < 86400) return relativeFormat.format(Math.round(diff / 3600), 'hour')
  if (abs < 86400 * 30) return relativeFormat.format(Math.round(diff / 86400), 'day')
  return formatDate(seconds)
}

export function uploadSourceLabel(source?: string) {
  if (!source || source === 'admin') return t('format.admin')
  return t('format.tokenSource', { source })
}

export const projectTabs = [
  { id: 'builds', path: '', label: 'tabs.builds' },
  { id: 'tokens', path: '/tokens', label: 'tabs.tokens' },
  { id: 'settings', path: '/settings', label: 'tabs.settings' },
] as const

export type ProjectTab = (typeof projectTabs)[number]['id']
export function projectTab(path?: string): ProjectTab {
  return projectTabs.find(tab => tab.id === path)?.id ?? 'builds'
}

export type ProjectSort = 'updated' | 'name' | 'builds' | 'downloads'
export type ProjectFilters = { query: string; platform: '' | keyof typeof platforms; sort: ProjectSort }

type ColorSchemeOverride = 'light' | 'dark' | null

function readStoredScheme(): ColorSchemeOverride {
  try {
    const val = localStorage.getItem('color-scheme')
    return val === 'light' || val === 'dark' ? val : null
  } catch {
    return null
  }
}

function systemPrefersDark() {
  return window.matchMedia('(prefers-color-scheme: dark)').matches
}

function applyScheme(override: ColorSchemeOverride) {
  const metaContent = override ?? 'light dark'
  const meta = document.querySelector('meta[name="color-scheme"]')
  if (meta) meta.setAttribute('content', metaContent)
  const isDark = override === 'dark' || (override === null && systemPrefersDark())
  document.documentElement.classList.toggle('dark', isDark)
}

export function useColorScheme() {
  const [override, setOverride] = useState<ColorSchemeOverride>(readStoredScheme)
  const [sysDark, setSysDark] = useState(systemPrefersDark)

  const resolved: 'light' | 'dark' = override ?? (sysDark ? 'dark' : 'light')

  useEffect(() => {
    applyScheme(override)
  }, [override, sysDark])

  useEffect(() => {
    const media = window.matchMedia('(prefers-color-scheme: dark)')
    const onMedia = (event: MediaQueryListEvent) => setSysDark(event.matches)
    const onStorage = (event: StorageEvent) => {
      if (event.key === 'color-scheme' || event.key === null) {
        setOverride(readStoredScheme())
      }
    }
    media.addEventListener('change', onMedia)
    window.addEventListener('storage', onStorage)
    return () => {
      media.removeEventListener('change', onMedia)
      window.removeEventListener('storage', onStorage)
    }
  }, [])

  function toggle() {
    const target: 'light' | 'dark' = resolved === 'dark' ? 'light' : 'dark'
    const currentSys: 'light' | 'dark' = systemPrefersDark() ? 'dark' : 'light'
    const next: ColorSchemeOverride = target === currentSys ? null : target
    try {
      if (next === null) {
        localStorage.removeItem('color-scheme')
      } else {
        localStorage.setItem('color-scheme', next)
      }
    } catch {
      // Still apply in memory even when storage is blocked.
    }
    setOverride(next)
  }

  return { resolved, override, toggle }
}
