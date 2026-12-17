import i18next from 'i18next'
import { useTranslation } from 'react-i18next'
import { useCallback, useEffect, useMemo, useRef, useState } from 'react'
import type { FormEvent } from 'react'
import { CheckCircle2, Clock3, Download, Eraser, FileText, History, QrCode, Search, Trash2 } from 'lucide-react'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Card, CardContent, CardHeader, CardTitle } from '@/components/ui/card'
import { DialogFooter } from '@/components/ui/dialog'
import { Input } from '@/components/ui/input'
import { InputGroup, InputGroupAddon, InputGroupInput } from '@/components/ui/input-group'
import { Label } from '@/components/ui/label'
import { Select, SelectContent, SelectGroup, SelectItem, SelectTrigger, SelectValue } from '@/components/ui/select'
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from '@/components/ui/table'
import { Distributionv1BuildStatus } from './api/swagger/Api'
import type { Distributionv1GetBuildResponse } from './api/swagger/Api'
import { errorMessage, fileSize, formatDate, formatRelative, formatVersion, maxKeepLatest, pageSize, uploadSourceLabel } from './console'
import { useToast } from './toast-context'
import { AppIcon, ConfirmAction, ErrorAlert, ListState, Modal, Pagination } from './ui'
import { ShareModal } from './ShareLinks'
import { useRequest } from './useRequest'
import type { RefreshProps } from './projectTypes'
import { BuildDetailModal } from './BuildDetailModal'

const defaultKeepLatest = 10

function BuildSearch({ onSearch }: { onSearch: (query: string) => void }) {
  const { t } = useTranslation()
  const timer = useRef<number>(undefined)
  useEffect(() => () => window.clearTimeout(timer.current), [])

  return (
    <InputGroup className="w-full sm:w-80">
      <InputGroupAddon><Search /></InputGroupAddon>
      <InputGroupInput
        aria-label={t('builds.filterAria')}
        placeholder={t('builds.searchPlaceholder')}
        type="search"
        onChange={event => {
          const query = event.target.value.trim()
          window.clearTimeout(timer.current)
          timer.current = window.setTimeout(() => onSearch(query), 220)
        }}
      />
    </InputGroup>
  )
}

export function Builds({
  project,
  client,
  revision,
  onRefreshProjects,
}: RefreshProps & { revision: number }) {
  const { t } = useTranslation()
  const [page, setPage] = useState(0)
  const [query, setQuery] = useState('')
  const [status, setStatus] = useState<'all' | 'ready' | 'pending'>('all')
  const [selected, setSelected] = useState<string[]>([])
  const [changes, reload] = useState(0)
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState('')
  const [sharing, setSharing] = useState<Distributionv1GetBuildResponse>()
  const [inspecting, setInspecting] = useState<Distributionv1GetBuildResponse>()
  const [cleaning, setCleaning] = useState(false)
  const [keepLatest, setKeepLatest] = useState('')
  const [cleanupError, setCleanupError] = useState('')
  const { notify } = useToast()

  const loadBuilds = useCallback(async (signal: AbortSignal) => {
    setSelected([])
    setError('')
    const { data } = await client.v1.projectsBuildsList(
      project.id,
      { page, page_size: pageSize, query: query || undefined, status },
      { signal },
    )
    if (!data?.data) throw new Error(i18next.t('error.requestFailed'))
    return data.data
  }, [client, project.id, page, query, status])
  const results = useRequest(loadBuilds, revision + changes)
  const builds = results.data?.builds
  const total = results.data?.total_size ?? 0
  const filtered = !!query || status !== 'all'

  const search = useCallback((value: string) => {
    setPage(0)
    setQuery(value)
  }, [])

  const pageIds = useMemo(
    () => (builds ?? []).map(item => item.build?.upload_id).filter((id): id is string => Boolean(id)),
    [builds],
  )
  const allSelected = pageIds.length > 0 && pageIds.every(id => selected.includes(id))

  function toggleOne(id: string) {
    setSelected(prev => prev.includes(id) ? prev.filter(item => item !== id) : [...prev, id])
  }

  function toggleAll() {
    setSelected(allSelected ? [] : pageIds)
  }

  async function removeOne(id: string) {
    setBusy(true)
    setError('')
    try {
      await client.v1.buildsDelete(id)
      if (page > 0 && builds?.length === 1) setPage(page - 1)
      reload(value => value + 1)
      onRefreshProjects()
      notify(t('builds.deleted'))
    } catch (err) {
      setError(errorMessage(err))
    } finally {
      setBusy(false)
    }
  }

  async function removeBatch() {
    if (selected.length === 0) return
    setBusy(true)
    setError('')
    try {
      const { data } = await client.v1.buildsBatchDeleteCreate({ upload_ids: selected })
      const count = data.data?.deleted_upload_ids?.length ?? selected.length
      if (page > 0 && builds && selected.length >= builds.length) setPage(page - 1)
      setSelected([])
      reload(value => value + 1)
      onRefreshProjects()
      notify(t('builds.batchDeleted', { count }))
    } catch (err) {
      setError(errorMessage(err))
    } finally {
      setBusy(false)
    }
  }

  function openCleanup() {
    setKeepLatest(String(project.max_builds || defaultKeepLatest))
    setCleanupError('')
    setCleaning(true)
  }

  async function cleanup(event: FormEvent<HTMLFormElement>) {
    event.preventDefault()
    const keep = Number(keepLatest)
    if (!Number.isInteger(keep) || keep < 1 || keep > maxKeepLatest) {
      setCleanupError(t('builds.cleanup.invalid', { max: maxKeepLatest }))
      return
    }
    setBusy(true)
    setCleanupError('')
    try {
      const { data } = await client.v1.projectsBuildsCleanupCreate(project.id, { keep_latest: keep })
      setCleaning(false)
      setPage(0)
      reload(value => value + 1)
      onRefreshProjects()
      notify(t('builds.cleanup.done', { count: data.data?.removed_count ?? 0 }))
    } catch (err) {
      // Some builds may already be gone when a delete fails midway.
      setCleanupError(errorMessage(err))
      reload(value => value + 1)
      onRefreshProjects()
    } finally {
      setBusy(false)
    }
  }

  return (
    <Card className="gap-0 pb-0">
      <CardHeader className="gap-3 pb-4">
        <div className="flex flex-wrap items-center justify-between gap-3">
          <div className="flex items-center gap-2">
            <CardTitle role="heading" aria-level={2}>{t('builds.title')}</CardTitle>
            {total > 0 ? <Badge variant="secondary" className="tabular-nums">{total}</Badge> : null}
          </div>
          <div className="flex w-full flex-wrap items-center gap-2 sm:w-auto">
            <BuildSearch onSearch={search} />
            <Select
              value={status}
              onValueChange={val => {
                setPage(0)
                setStatus(val === 'ready' || val === 'pending' ? val : 'all')
              }}
            >
              <SelectTrigger aria-label={t('builds.filterStatus')} className="w-full sm:w-36"><SelectValue /></SelectTrigger>
              <SelectContent>
                <SelectGroup>
                  <SelectItem value="all">{t('builds.status.all')}</SelectItem>
                  <SelectItem value="ready">{t('builds.status.ready')}</SelectItem>
                  <SelectItem value="pending">{t('builds.status.pending')}</SelectItem>
                </SelectGroup>
              </SelectContent>
            </Select>
            <Button type="button" variant="outline" onClick={openCleanup} disabled={busy}>
              <Eraser />{t('builds.cleanup.button')}
            </Button>
          </div>
        </div>

        {builds?.length && selected.length > 0 ? (
          <div className="flex flex-wrap items-center justify-between gap-2 rounded-lg border bg-muted/45 px-3 py-2 text-sm">
            <span className="font-medium tabular-nums">{t('builds.selected', { count: selected.length })}</span>
            <div className="flex flex-wrap items-center gap-2">
              <Button type="button" variant="ghost" size="sm" onClick={() => setSelected([])}>{t('builds.clearSelection')}</Button>
              <ConfirmAction
                label={t('builds.batchDelete')}
                variant="destructive"
                title={t('builds.batchDeleteTitle', { count: selected.length })}
                description={t('builds.batchDeleteDesc')}
                disabled={busy}
                onConfirm={removeBatch}
              />
            </div>
          </div>
        ) : null}
      </CardHeader>

      {error ? <CardContent className="pb-4"><ErrorAlert message={error} /></CardContent> : null}
      {!builds?.length ? (
        <ListState
          loadingLabel={t('builds.loading')}
          error={results.error}
          retry={() => reload(value => value + 1)}
          loading={results.loading}
          icon={History}
          title={filtered ? t('builds.noMatch') : t('builds.none')}
          description={filtered ? t('builds.noMatchHint') : t('builds.noneHint')}
        />
      ) : null}

      {builds?.length ? (
        <div tabIndex={0} role="region" aria-label={t('builds.listAria')} className="overflow-x-auto">
          <Table>
            <TableHeader className="border-t bg-muted/45">
              <TableRow>
                <TableHead className="w-10 pl-4 sm:pl-6">
                  <input
                    type="checkbox"
                    aria-label={t('builds.selectAll')}
                    checked={allSelected}
                    onChange={toggleAll}
                    className="size-4 rounded border-input accent-primary"
                  />
                </TableHead>
                <TableHead>{t('builds.col.version')}</TableHead>
                <TableHead className="hidden sm:table-cell">{t('builds.col.status')}</TableHead>
                <TableHead className="hidden lg:table-cell">{t('builds.col.source')}</TableHead>
                <TableHead className="hidden sm:table-cell">{t('builds.col.downloads')}</TableHead>
                <TableHead className="hidden md:table-cell">{t('builds.col.size')}</TableHead>
                <TableHead className="hidden md:table-cell">{t('builds.col.published')}</TableHead>
                <TableHead className="w-28 pr-4 text-right sm:w-auto sm:pr-6">{t('builds.col.actions')}</TableHead>
              </TableRow>
            </TableHeader>
            <TableBody>
              {builds.map(entry => {
                const build = entry.build
                const id = build?.upload_id
                if (!id) return null
                const ready = build.status === Distributionv1BuildStatus.BuildStatusBUILDSTATUSREADY
                const checked = selected.includes(id)
                const statusBadge = (
                  <Badge variant={ready ? 'secondary' : 'outline'}>
                    {ready ? <CheckCircle2 /> : <Clock3 />}
                    {ready ? t('builds.status.ready') : t('builds.status.pending')}
                  </Badge>
                )
                return (
                  <TableRow key={id} data-state={checked ? 'selected' : undefined}>
                    <TableCell className="pl-4 sm:pl-6">
                      <input
                        type="checkbox"
                        aria-label={t('builds.select', { version: formatVersion(build.bundle_version, build.build_number) })}
                        checked={checked}
                        onChange={() => toggleOne(id)}
                        className="size-4 rounded border-input accent-primary"
                      />
                    </TableCell>
                    <TableCell className="max-w-0 py-3 whitespace-normal sm:min-w-44">
                      <div className="flex items-start gap-2.5">
                        <div className="hidden sm:block">
                          <AppIcon iconUrl={build.icon_url} platform={build.platform} alt={build.app_title ?? ''} size="sm" />
                        </div>
                        <div className="min-w-0">
                          <button
                            type="button"
                            className="text-left font-medium hover:underline wrap-anywhere"
                            onClick={() => setInspecting(entry)}
                          >
                            {ready ? formatVersion(build.bundle_version, build.build_number) : t('builds.pendingBuild')}
                          </button>
                          <p className="truncate text-xs text-muted-foreground">
                            {build.app_title || id}
                          </p>
                          <div className="mt-1 sm:hidden">{statusBadge}</div>
                          {build.release_notes ? (
                            <p className="mt-0.5 line-clamp-1 max-w-sm text-xs text-muted-foreground wrap-anywhere">
                              {build.release_notes}
                            </p>
                          ) : null}
                        </div>
                      </div>
                    </TableCell>
                    <TableCell className="hidden sm:table-cell">
                      {statusBadge}
                    </TableCell>
                    <TableCell className="hidden max-w-36 text-xs whitespace-normal text-muted-foreground wrap-anywhere lg:table-cell">
                      {uploadSourceLabel(build.upload_source)}
                    </TableCell>
                    <TableCell className="hidden text-muted-foreground tabular-nums sm:table-cell">
                      <span className="inline-flex items-center gap-1">
                        <Download className="size-3" />
                        {build.download_count ?? 0}
                      </span>
                    </TableCell>
                    <TableCell className="hidden text-muted-foreground tabular-nums md:table-cell">
                      {build.file_size ? fileSize(build.file_size) : '—'}
                    </TableCell>
                    <TableCell className="hidden max-w-36 whitespace-normal text-muted-foreground tabular-nums md:table-cell" title={formatDate(build.created_at?.seconds)}>
                      {formatRelative(build.created_at?.seconds)}
                    </TableCell>
                    <TableCell className="pr-2 text-right sm:pr-4">
                      <div className="flex justify-end gap-0.5">
                        <Button variant="ghost" size="sm" type="button" className="max-lg:size-8 max-lg:p-0" title={t('builds.details')} onClick={() => setInspecting(entry)}>
                          <FileText /><span className="max-lg:sr-only">{t('builds.details')}</span>
                        </Button>
                        {entry.install_url ? (
                          <Button variant="ghost" size="sm" type="button" className="max-lg:size-8 max-lg:p-0" title={t('builds.share')} onClick={() => setSharing(entry)}>
                            <QrCode /><span className="max-lg:sr-only">{t('builds.share')}</span>
                          </Button>
                        ) : null}
                        <ConfirmAction
                          compactIcon={Trash2}
                          label={t('builds.delete')}
                          title={t('builds.deleteTitle')}
                          description={t('builds.deleteDesc')}
                          disabled={busy}
                          onConfirm={() => removeOne(id)}
                        />
                      </div>
                    </TableCell>
                  </TableRow>
                )
              })}
            </TableBody>
          </Table>
        </div>
      ) : null}

      {results.data ? <Pagination page={page} pages={results.data.total_page ?? 0} total={total} setPage={setPage} /> : null}

      {sharing?.install_url ? (
        <ShareModal
          title={t('builds.shareTitle')}
          subtitle={`${sharing.build?.app_title || project.name} · ${formatVersion(sharing.build?.bundle_version, sharing.build?.build_number)}`}
          buildUrl={sharing.install_url}
          projectUrl={project.project_url}
          defaultMode="build"
          passwordProtected={project.password_protected}
          close={() => setSharing(undefined)}
        />
      ) : null}

      {inspecting ? (
        <BuildDetailModal
          client={client}
          project={project}
          entry={inspecting}
          close={() => setInspecting(undefined)}
          onUpdated={updated => {
            setInspecting(updated)
            reload(value => value + 1)
            onRefreshProjects()
          }}
        />
      ) : null}

      {cleaning ? (
        <Modal
          title={t('builds.cleanup.title')}
          description={t('builds.cleanup.desc')}
          close={() => setCleaning(false)}
          busy={busy}
        >
          <form className="grid gap-4" onSubmit={cleanup}>
            <div className="grid gap-2">
              <Label htmlFor="cleanup-keep">{t('builds.cleanup.keepLatest')}</Label>
              <Input
                id="cleanup-keep"
                type="number"
                inputMode="numeric"
                min={1}
                max={maxKeepLatest}
                value={keepLatest}
                onChange={e => setKeepLatest(e.target.value)}
                required
                autoFocus
              />
              <p className="text-xs text-muted-foreground">{t('builds.cleanup.hint')}</p>
            </div>
            {cleanupError ? <ErrorAlert message={cleanupError} /> : null}
            <DialogFooter>
              <Button variant="outline" type="button" onClick={() => setCleaning(false)} disabled={busy}>{t('common.cancel')}</Button>
              <Button variant="destructive" type="submit" disabled={busy}>
                {busy ? t('builds.cleanup.running') : t('builds.cleanup.confirm')}
              </Button>
            </DialogFooter>
          </form>
        </Modal>
      ) : null}
    </Card>
  )
}

