import type { TFunction } from 'i18next'
import { useTranslation } from 'react-i18next'
import { useState } from 'react'
import type { ReactNode } from 'react'
import {
  Boxes, Download, HardDrive, Layers, Link2, Loader2, RefreshCw, Server, Trash2, UploadCloud,
} from 'lucide-react'
import { Button } from '@/components/ui/button'
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from '@/components/ui/card'
import { cn } from '@/lib/utils'
import type { Api } from './api/swagger/Api'
import { useOverview, useSystemSettings } from './useRequest'
import { errorMessage, fileSize } from './console'
import { useToast } from './toast-context'
import { CopyField, ErrorAlert, LoadingState, Metrics } from './ui'
import StorageHealth from './StorageHealth'

export default function SystemSettings({ client }: { client: Api<never> }) {
  const { t } = useTranslation()
  const [error, setError] = useState('')
  const [sweeping, setSweeping] = useState(false)
  const [revision, setRevision] = useState(0)
  const { notify } = useToast()
  const config = useSystemSettings(client, revision)
  const metrics = useOverview(client, revision)
  const settings = config.data
  const overview = metrics.data
  const busy = config.loading || metrics.loading
  const loadError = config.error || metrics.error

  function refresh() {
    setError('')
    setRevision(value => value + 1)
  }

  async function triggerSweep() {
    setSweeping(true)
    setError('')
    try {
      const { data } = await client.v1.systemSweepCreate()
      const removedPending = data.data?.removed_pending_builds ?? 0
      const removedSessions = data.data?.removed_expired_sessions ?? 0
      notify(t('settings.sweepDone', { pending: removedPending, sessions: removedSessions }))
      refresh()
    } catch (err) {
      setError(errorMessage(err))
    } finally {
      setSweeping(false)
    }
  }

  return (
    <div className="flex flex-col gap-5 sm:gap-6">
      <div className="flex flex-col justify-between gap-4 lg:flex-row lg:items-center">
        <div className="flex flex-col gap-1">
          <h1 className="text-2xl leading-tight font-semibold tracking-tight sm:text-3xl">{t('nav.settings')}</h1>
          <p className="text-sm text-muted-foreground">{t('settings.subtitle')}</p>
        </div>
        <div className="flex shrink-0 flex-wrap items-center gap-2">
          <Button variant="outline" type="button" disabled={sweeping || busy || !settings} onClick={triggerSweep}>
            {sweeping ? <Loader2 className="motion-safe:animate-spin" /> : <Trash2 />}
            {sweeping ? t('settings.sweeping') : t('settings.sweep')}
          </Button>
          <Button variant="outline" type="button" disabled={sweeping || busy} onClick={refresh}>
            <RefreshCw className={cn(busy && 'motion-safe:animate-spin')} />
            {busy ? t('common.reading') : t('common.refresh')}
          </Button>
        </div>
      </div>

      {error ? <ErrorAlert message={error} /> : null}
      {loadError ? <ErrorAlert message={loadError} retry={refresh} /> : null}
      {busy && !settings && !overview ? <Card><LoadingState label={t('settings.loading')} /></Card> : null}

      {overview ? (
        <Metrics
          label={t('settings.metrics')}
          items={[
            { icon: Layers, label: t('metric.projects'), value: overview.project_count ?? 0 },
            { icon: Boxes, label: t('metric.builds'), value: `${overview.ready_build_count ?? 0} / ${overview.pending_build_count ?? 0}` },
            { icon: Download, label: t('metric.downloads'), value: overview.total_downloads ?? 0 },
            { icon: HardDrive, label: t('metric.storage'), value: fileSize(overview.total_file_size ?? 0) },
          ]}
        />
      ) : null}

      {settings ? (
        <div className="grid gap-5 lg:grid-cols-2">
          <StorageHealth client={client} />
          <Card className="lg:col-span-2">
            <CardHeader>
              <CardTitle role="heading" aria-level={2} className="flex items-center gap-2">
                <Link2 className="size-4 text-primary" />{t('settings.dist.title')}
              </CardTitle>
              <CardDescription>{t('settings.dist.desc')}</CardDescription>
            </CardHeader>
            <CardContent>
              <dl className="divide-y">
                <Setting label={t('settings.dist.publicBase')}><CopyField label={t('settings.dist.publicBase')} value={settings.public_base_url ?? ''} /></Setting>
                <Setting label={t('settings.dist.uploadBase')}><CopyField label={t('settings.dist.uploadBase')} value={settings.upload_base_url ?? ''} /></Setting>
                <Setting label={t('settings.dist.downloadBase')}><CopyField label={t('settings.dist.downloadBase')} value={settings.download_base_url ?? ''} /></Setting>
              </dl>
            </CardContent>
          </Card>

          <Card>
            <CardHeader>
              <CardTitle role="heading" aria-level={2} className="flex items-center gap-2">
                <UploadCloud className="size-4 text-primary" />{t('settings.policy.title')}
              </CardTitle>
            </CardHeader>
            <CardContent>
              <dl className="divide-y">
                <Setting label={t('settings.policy.maxUpload')}>{settings.max_upload_bytes ? fileSize(settings.max_upload_bytes) : '—'}</Setting>
                <Setting label={t('settings.policy.grantTtl')}>{duration(t, settings.upload_grant_seconds)}</Setting>
                <Setting label={t('settings.policy.autoCleanup')}>{settings.pending_cleanup_enabled ? t('settings.policy.enabled') : t('settings.policy.disabled')}</Setting>
                {settings.pending_cleanup_enabled ? (
                  <>
                    <Setting label={t('settings.policy.interval')}>{duration(t, settings.pending_cleanup_interval_seconds)}</Setting>
                    <Setting label={t('settings.policy.pendingTtl')}>{duration(t, settings.pending_upload_ttl_seconds)}</Setting>
                  </>
                ) : null}
              </dl>
            </CardContent>
          </Card>

          <Card>
            <CardHeader>
              <CardTitle role="heading" aria-level={2} className="flex items-center gap-2">
                <Server className="size-4 text-primary" />{t('settings.service.title')}
              </CardTitle>
            </CardHeader>
            <CardContent>
              <dl className="divide-y">
                <Setting label={t('auth.username')}>{settings.administrator}</Setting>
                <Setting label={t('settings.service.brand')}>{settings.install_page_title}</Setting>
                <Setting label={t('settings.service.version')}><code className="font-mono text-xs wrap-anywhere">{settings.version}</code></Setting>
              </dl>
            </CardContent>
          </Card>
        </div>
      ) : null}
    </div>
  )
}

function Setting({ label, children }: { label: string; children: ReactNode }) {
  return (
    <div className="grid items-center gap-2 py-3 first:pt-0 last:pb-0 sm:grid-cols-[minmax(11rem,1fr)_minmax(0,3fr)] sm:gap-4">
      <dt className="text-sm text-muted-foreground">{label}</dt>
      <dd className="min-w-0 text-sm wrap-anywhere">{children}</dd>
    </div>
  )
}

function duration(t: TFunction, seconds?: number) {
  if (!seconds) return '—'
  if (seconds % 3600 === 0) return t('format.hours', { count: seconds / 3600 })
  if (seconds % 60 === 0) return t('format.minutes', { count: seconds / 60 })
  return t('format.seconds', { count: seconds })
}
