import { useTranslation } from 'react-i18next'
import { useState } from 'react'
import { HardDriveDownload, Loader2, ScanSearch } from 'lucide-react'
import { Button } from '@/components/ui/button'
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from '@/components/ui/card'
import type { Api, Distributionv1GetStorageAuditResponse } from './api/swagger/Api'
import { errorMessage, fileSize } from './console'
import { useToast } from './toast-context'
import { ConfirmAction, ErrorAlert } from './ui'

export default function StorageHealth({ client }: { client: Api<never> }) {
  const { t } = useTranslation()
  const { notify } = useToast()
  const [report, setReport] = useState<Distributionv1GetStorageAuditResponse>()
  const [busy, setBusy] = useState<'check' | 'remove'>()
  const [error, setError] = useState('')

  async function check() {
    setBusy('check')
    setError('')
    try {
      const { data } = await client.v1.systemStorageList()
      if (!data.data) throw new Error(t('settings.storage.failed'))
      setReport(data.data)
    } catch (err) {
      setError(errorMessage(err))
    } finally {
      setBusy(undefined)
    }
  }

  async function remove() {
    setBusy('remove')
    setError('')
    try {
      const { data } = await client.v1.systemStorageCleanupCreate()
      notify(t('settings.storage.removed', { count: data.data?.removed_files ?? 0, size: fileSize(data.data?.removed_bytes ?? 0) }))
    } catch (err) {
      setError(errorMessage(err))
      return setBusy(undefined)
    }
    setBusy(undefined)
    await check()
  }

  const orphans = report?.orphan_files ?? 0
  const missing = report?.missing_builds ?? 0
  const unrecognized = report?.unrecognized_files ?? 0
  const clean = !!report && orphans === 0 && missing === 0

  return (
    <Card className="lg:col-span-2">
      <CardHeader className="flex flex-wrap items-start justify-between gap-3">
        <div className="space-y-1">
          <CardTitle role="heading" aria-level={2} className="flex items-center gap-2">
            <HardDriveDownload className="size-4 text-primary" />{t('settings.storage.title')}
          </CardTitle>
          <CardDescription>{t('settings.storage.desc')}</CardDescription>
        </div>
        <Button variant="outline" type="button" disabled={!!busy} onClick={check}>
          {busy === 'check' ? <Loader2 className="motion-safe:animate-spin" /> : <ScanSearch />}
          {busy === 'check' ? t('settings.storage.checking') : t('settings.storage.check')}
        </Button>
      </CardHeader>
      {error || report ? (
        <CardContent className="grid gap-4">
          {error ? <ErrorAlert message={error} /> : null}
          {report ? (
            <dl className="divide-y text-sm">
              <Row label={t('settings.storage.scanned')}>
                {report.scanned_files ?? 0} · {fileSize(report.scanned_bytes ?? 0)}
              </Row>
              {orphans > 0 ? (
                <Row label={t('settings.storage.orphans')} hint={t('settings.storage.orphansHint')}>
                  <div className="flex flex-wrap items-center gap-3">
                    <span>{t('settings.storage.orphansValue', { count: orphans, size: fileSize(report.orphan_bytes ?? 0) })}</span>
                    <ConfirmAction
                      label={busy === 'remove' ? t('settings.storage.removing') : t('settings.storage.remove')}
                      variant="outline"
                      title={t('settings.storage.removeTitle', { count: orphans })}
                      description={t('settings.storage.removeDesc')}
                      disabled={!!busy}
                      onConfirm={remove}
                    />
                  </div>
                </Row>
              ) : null}
              {unrecognized > 0 ? (
                <Row label={t('settings.storage.unrecognized')} hint={t('settings.storage.unrecognizedHint')}>{unrecognized}</Row>
              ) : null}
              {missing > 0 ? (
                <Row label={t('settings.storage.missing')} hint={t('settings.storage.missingHint')}>
                  <span className="font-medium text-destructive">{missing}</span>
                  <ul className="mt-1 flex flex-col gap-0.5">
                    {report.missing_upload_ids?.map(id => (
                      <li key={id}><code className="font-mono text-xs">{id}</code></li>
                    ))}
                  </ul>
                </Row>
              ) : null}
            </dl>
          ) : null}
          {clean ? <p role="status" className="text-sm text-muted-foreground">{t('settings.storage.clean')}</p> : null}
        </CardContent>
      ) : null}
    </Card>
  )
}

function Row({ label, hint, children }: { label: string; hint?: string; children: React.ReactNode }) {
  return (
    <div className="grid gap-1 py-3 first:pt-0 last:pb-0 sm:grid-cols-[minmax(11rem,1fr)_minmax(0,3fr)] sm:gap-4">
      <dt className="text-muted-foreground">
        {label}
        {hint ? <span className="block text-xs">{hint}</span> : null}
      </dt>
      <dd className="min-w-0 wrap-anywhere">{children}</dd>
    </div>
  )
}
