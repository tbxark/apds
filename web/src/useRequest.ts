import i18next from 'i18next'
import type { Api } from './api/swagger/Api'
import { useCallback, useEffect, useMemo, useState } from 'react'
import { errorMessage } from './console'

type Loader<T> = (signal: AbortSignal) => Promise<T>

type Result<T> = {
  load: Loader<T>
  revision: number
  data?: T
  error?: string
}

// A changed loader (page, filters or project) must never expose the previous response.
export function useRequest<T>(load: Loader<T> | undefined, revision = 0) {
  const [result, setResult] = useState<Result<T>>()
  const current = result && result.load === load && result.revision === revision ? result : undefined

  useEffect(() => {
    if (!load) return
    const controller = new AbortController()
    const { signal } = controller
    load(signal).then(data => {
      if (!signal.aborted) setResult({ load, revision, data })
    }).catch((err: unknown) => {
      if (!signal.aborted) setResult({ load, revision, error: errorMessage(err) })
    })
    return () => controller.abort()
  }, [load, revision])

  return { data: current?.data, error: current?.error, loading: !!load && !current }
}

export function useOverview(client: Api<never>, revision: number, enabled = true) {
  const load = useMemo(() => enabled ? async (signal: AbortSignal) => {
    const { data } = await client.v1.systemOverviewList({ signal })
    if (!data?.data) throw new Error(i18next.t('error.requestFailed'))
    return data.data
  } : undefined, [client, enabled])
  return useRequest(load, revision)
}

export function useSystemSettings(client: Api<never>, revision = 0) {
  const load = useCallback(async (signal: AbortSignal) => {
    const { data } = await client.v1.systemSettingsList({ signal })
    if (!data?.data) throw new Error(i18next.t('settings.loadFailed'))
    return data.data
  }, [client])
  return useRequest(load, revision)
}
