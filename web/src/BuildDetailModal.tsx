import { useTranslation } from 'react-i18next'
import { useEffect, useState } from 'react'
import type { FormEvent } from 'react'
import { ArrowUpRight, CheckCircle2 } from 'lucide-react'
import { Button } from '@/components/ui/button'
import { DialogFooter } from '@/components/ui/dialog'
import { Label } from '@/components/ui/label'
import { Textarea } from '@/components/ui/textarea'
import { Distributionv1BuildStatus } from './api/swagger/Api'
import { ProvisionPanel } from './ProvisionPanel'
import type { Api, Distributionv1GetBuildResponse, Distributionv1ProvisionProfile } from './api/swagger/Api'
import { errorMessage, fileSize, formatDate, formatVersion, platformName, platforms, uploadSourceLabel } from './console'
import type { Project } from './console'
import { CopyField, ErrorAlert, Modal } from './ui'
import { QRCodeBox } from './ShareLinks'

export function BuildDetailModal({
  client,
  project,
  entry,
  close,
  onUpdated,
}: {
  client: Api<never>
  project: Project
  entry: Distributionv1GetBuildResponse
  close: () => void
  onUpdated: (entry: Distributionv1GetBuildResponse) => void
}) {
  const { t } = useTranslation()
  const build = entry.build
  const uploadId = build?.upload_id ?? ''
  const [notes, setNotes] = useState(build?.release_notes ?? '')
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState('')
  const [savedNotice, setSavedNotice] = useState(false)
  const [provision, setProvision] = useState<Distributionv1ProvisionProfile>()
  const [provisionError, setProvisionError] = useState('')
  const isReadyIOS = build?.platform === platforms.ios && build.status === Distributionv1BuildStatus.BuildStatusBUILDSTATUSREADY

  useEffect(() => {
    if (!uploadId || !isReadyIOS) return
    let cancelled = false
    client.v1.buildsProvisionList(uploadId)
      .then(({ data }) => {
        if (cancelled) return
        setProvision(data.data?.provision)
        setProvisionError('')
      })
      .catch((err: unknown) => {
        if (cancelled) return
        setProvision(undefined)
        setProvisionError(errorMessage(err))
      })
    return () => { cancelled = true }
  }, [client, uploadId, isReadyIOS])

  async function saveNotes(event: FormEvent<HTMLFormElement>) {
    event.preventDefault()
    if (!uploadId) return
    setBusy(true)
    setError('')
    setSavedNotice(false)
    try {
      const { data } = await client.v1.buildsPartialUpdate(uploadId, { release_notes: notes })
      if (!data.data?.build) throw new Error(t('builds.noUpdated'))
      onUpdated({ build: data.data.build, install_url: data.data.install_url })
      setSavedNotice(true)
    } catch (err) {
      setError(errorMessage(err))
    } finally {
      setBusy(false)
    }
  }

  return (
    <Modal
      title={`${build?.app_title || project.name} ${formatVersion(build?.bundle_version, build?.build_number)}`}
      description={`${platformName(build?.platform)} · ${build?.bundle_id || project.bundle_id}`}
      close={close}
      busy={busy}
      className="sm:max-w-xl"
    >
      <div className="grid gap-4">
        <dl className="grid grid-cols-2 gap-3 rounded-xl border bg-muted/30 p-3.5 text-xs">
          <div>
            <dt className="text-muted-foreground">{t('builds.uploadId')}</dt>
            <dd className="mt-0.5 font-mono break-all text-foreground">{uploadId}</dd>
          </div>
          <div>
            <dt className="text-muted-foreground">{t('builds.fileSize')}</dt>
            <dd className="mt-0.5 font-medium text-foreground tabular-nums">{build?.file_size ? fileSize(build.file_size) : '—'}</dd>
          </div>
          <div>
            <dt className="text-muted-foreground">{t('builds.source')}</dt>
            <dd className="mt-0.5 font-medium text-foreground wrap-anywhere">{uploadSourceLabel(build?.upload_source)}</dd>
          </div>
          <div>
            <dt className="text-muted-foreground">{t('builds.downloadCount')}</dt>
            <dd className="mt-0.5 font-medium text-foreground tabular-nums">{build?.download_count ?? 0}</dd>
          </div>
          <div>
            <dt className="text-muted-foreground">{t('detail.createdAt')}</dt>
            <dd className="mt-0.5 text-foreground tabular-nums">{formatDate(build?.created_at?.seconds)}</dd>
          </div>
          <div>
            <dt className="text-muted-foreground">{t('builds.finalizedAt')}</dt>
            <dd className="mt-0.5 text-foreground tabular-nums">{formatDate(build?.ready_at?.seconds)}</dd>
          </div>
        </dl>

        {provision ? <ProvisionPanel provision={provision} /> : null}
        {provisionError ? <ErrorAlert message={t('provision.loadFailed', { message: provisionError })} /> : null}

        {entry.install_url ? (
          <div className="flex flex-col items-center gap-4 rounded-xl border bg-muted/25 p-4 sm:flex-row">
            <QRCodeBox value={entry.install_url} size={112} />
            <div className="min-w-0 flex-1 space-y-2.5">
              <p className="text-xs font-medium text-muted-foreground">{t('builds.buildLink')}</p>
              <CopyField label={t('common.installLink')} value={entry.install_url} />
              <Button asChild variant="outline" size="sm">
                <a href={entry.install_url} target="_blank" rel="noreferrer">{t('common.openInstallPage')}<ArrowUpRight /></a>
              </Button>
            </div>
          </div>
        ) : null}

        <form className="grid gap-3" onSubmit={saveNotes}>
          <div className="grid gap-2">
            <Label htmlFor="detail-release-notes">{t('upload.releaseNotes')}</Label>
            <Textarea
              id="detail-release-notes"
              rows={4}
              maxLength={4000}
              value={notes}
              onChange={event => { setNotes(event.target.value); setSavedNotice(false) }}
              placeholder={t('builds.notesPlaceholder')}
            />
          </div>
          {error ? <ErrorAlert message={error} /> : null}
          {savedNotice ? (
            <p className="flex items-center gap-1.5 text-xs text-primary" role="status">
              <CheckCircle2 className="size-3.5" />{t('builds.notesSaved')}
            </p>
          ) : null}
          <DialogFooter>
            <Button type="button" variant="outline" onClick={close} disabled={busy}>{t('common.close')}</Button>
            <Button type="submit" disabled={busy || notes === (build?.release_notes ?? '')}>
              {busy ? t('builds.saving') : t('builds.saveNotes')}
            </Button>
          </DialogFooter>
        </form>
      </div>
    </Modal>
  )
}

