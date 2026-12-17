import i18next from 'i18next'
import { Trans, useTranslation } from 'react-i18next'
import { useCallback, useEffect, useMemo, useRef, useState } from 'react'
import type { FormEvent } from 'react'
import {
  ArrowUpRight, Boxes, CheckCircle2, Clock3, Download, Eraser, FileText, HardDrive, History, KeyRound,
  Link2, Loader2, Plus, QrCode, Search, Send, Settings2, ShieldCheck, Terminal, Trash2, Upload, Webhook,
} from 'lucide-react'
import { Badge } from '@/components/ui/badge'
import { Breadcrumb, BreadcrumbItem, BreadcrumbLink, BreadcrumbList, BreadcrumbPage, BreadcrumbSeparator } from '@/components/ui/breadcrumb'
import { Button } from '@/components/ui/button'
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from '@/components/ui/card'
import { DialogFooter } from '@/components/ui/dialog'
import { Input } from '@/components/ui/input'
import { InputGroup, InputGroupAddon, InputGroupInput } from '@/components/ui/input-group'
import { Label } from '@/components/ui/label'
import { RadioGroup, RadioGroupItem } from '@/components/ui/radio-group'
import { Select, SelectContent, SelectGroup, SelectItem, SelectTrigger, SelectValue } from '@/components/ui/select'
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from '@/components/ui/table'
import { Tabs, TabsContent, TabsList, TabsTrigger } from '@/components/ui/tabs'
import { Textarea } from '@/components/ui/textarea'
import { Distributionv1BuildStatus } from './api/swagger/Api'
import { ProvisionPanel } from './ProvisionPanel'
import type {
  Api, Distributionv1GetBuildResponse, Distributionv1ProvisionProfile, Distributionv1TestProjectWebhookResponse, Distributionv1Token,
} from './api/swagger/Api'
import {
  errorMessage, fileSize, formatDate, formatRelative, formatVersion,
  maxKeepLatest, pageSize, passwordMaxLength, passwordMinLength, platformName, platforms, projectTabs, uploadSourceLabel,
} from './console'
import type { Project, ProjectTab } from './console'
import { useToast } from './toast-context'
import {
  AccessBadge, AppIcon, CodeBlock, ConfirmAction, CopyField, ErrorAlert,
  ListState, Metrics, Modal, Pagination,
} from './ui'
import { QRCodeBox, ShareModal } from './ShareLinks'
import { useRequest, useSystemSettings } from './useRequest'
import UploadDialog from './UploadDialog'

type ProjectProps = {
  project: Project
  client: Api<never>
}

type RefreshProps = ProjectProps & { onRefreshProjects: () => void }

const tabIcons = { builds: Boxes, tokens: KeyRound, settings: Settings2 }

const defaultKeepLatest = 10

interface DetailProps extends RefreshProps {
  tab: ProjectTab
  onChanged: (project: Project) => void
  onDeleted: () => void
}

export default function ProjectDetail({
  project,
  client,
  tab,
  onChanged,
  onDeleted,
  onRefreshProjects,
}: DetailProps) {
  const { t } = useTranslation()
  const [buildRevision, reloadBuilds] = useState(0)
  const [uploading, setUploading] = useState(false)
  const [sharingProject, setSharingProject] = useState(false)
  const target = `#projects/${project.id}`

  return (
    <div className="flex flex-col gap-5">
      <Breadcrumb aria-label={t('detail.breadcrumb')}>
        <BreadcrumbList>
          <BreadcrumbItem><BreadcrumbLink href="#projects">{t('nav.dashboard')}</BreadcrumbLink></BreadcrumbItem>
          <BreadcrumbSeparator />
          <BreadcrumbItem className="min-w-0 flex-1"><BreadcrumbPage className="truncate">{project.name}</BreadcrumbPage></BreadcrumbItem>
        </BreadcrumbList>
      </Breadcrumb>

      <div className="flex flex-col items-start justify-between gap-4 md:flex-row">
        <div className="flex min-w-0 items-start gap-4">
          <AppIcon iconUrl={project.latest_build?.icon_url} platform={project.platform} alt={project.name ?? ''} size="lg" />
          <div className="flex min-w-0 flex-col gap-1.5">
            <div className="flex flex-wrap items-center gap-2">
              <h1 className="text-2xl leading-tight font-semibold tracking-tight wrap-anywhere sm:text-3xl">{project.name}</h1>
              <AccessBadge protectedDownload={project.password_protected} />
            </div>
            <div className="flex flex-wrap items-center gap-x-2.5 gap-y-1 text-xs text-muted-foreground sm:text-sm">
              <span className="wrap-anywhere">
                {platformName(project.platform)} · <code className="font-mono text-xs">{project.bundle_id}</code>
              </span>
              {project.latest_build ? (
                <span className="font-medium text-foreground wrap-anywhere">
                  <span className="sr-only">{t('detail.stat.latest')} </span>
                  {formatVersion(project.latest_build.bundle_version, project.latest_build.build_number)}
                </span>
              ) : null}
              {project.project_url && project.slug ? (
                <button
                  type="button"
                  className="inline-flex min-w-0 items-center gap-1 rounded-sm font-mono text-xs text-primary hover:underline"
                  onClick={() => setSharingProject(true)}
                >
                  <Link2 className="size-3.5 shrink-0" />
                  <span className="wrap-anywhere">/p/{project.slug}</span>
                </button>
              ) : null}
            </div>
            {project.description ? (
              <p className="max-w-2xl text-sm text-muted-foreground wrap-anywhere">{project.description}</p>
            ) : null}
          </div>
        </div>
        <div className="flex shrink-0 flex-wrap items-center gap-2 max-md:w-full max-md:*:flex-1">
          {project.project_url ? (
            <Button variant="outline" type="button" onClick={() => setSharingProject(true)}>
              <QrCode data-icon="inline-start" />{t('detail.share')}
            </Button>
          ) : null}
          <Button onClick={() => setUploading(true)}><Upload data-icon="inline-start" />{t('upload.title')}</Button>
        </div>
      </div>

      <Metrics
        label={t('grid.overview')}
        items={[
          { icon: Boxes, label: t('grid.stat.builds'), value: project.build_count ?? 0 },
          { icon: Download, label: t('detail.stat.downloads'), value: project.total_downloads ?? 0 },
          { icon: HardDrive, label: t('detail.stat.size'), value: fileSize(project.total_file_size ?? 0) },
          {
            icon: History,
            label: t('detail.stat.retention'),
            value: project.max_builds ? t('detail.retention.lastN', { count: project.max_builds }) : t('detail.retention.unlimited'),
          },
        ]}
      />

      <Tabs
        value={tab}
        onValueChange={value => {
          const next = projectTabs.find(item => item.id === value)
          if (next) window.location.hash = target + next.path
        }}
        activationMode="manual"
        className="min-w-0 gap-5"
      >
        <TabsList variant="line" aria-label={t('detail.tabsLabel')} className="w-full justify-start gap-0 border-b px-0 sm:gap-4">
          {projectTabs.map(item => {
            const Icon = tabIcons[item.id]
            return (
              <TabsTrigger key={item.id} value={item.id} className="px-1.5 sm:flex-none sm:px-3">
                <Icon className="hidden sm:block" />{t(item.label)}
              </TabsTrigger>
            )
          })}
        </TabsList>
        <TabsContent value="builds">
          <Builds
            project={project}
            client={client}
            revision={buildRevision}
            onRefreshProjects={onRefreshProjects}
          />
        </TabsContent>
        <TabsContent value="tokens">
          <Tokens project={project} client={client} />
        </TabsContent>
        <TabsContent value="settings">
          <ProjectSettings
            project={project}
            client={client}
            onChanged={onChanged}
            onDeleted={onDeleted}
            onRefreshProjects={onRefreshProjects}
          />
        </TabsContent>
      </Tabs>

      {uploading ? (
        <UploadDialog
          client={client}
          projects={[project]}
          initialProject={project}
          close={() => setUploading(false)}
          onUploaded={() => {
            reloadBuilds(value => value + 1)
            onRefreshProjects()
            window.location.hash = target
          }}
        />
      ) : null}

      {sharingProject && project.project_url ? (
        <ShareModal
          title={t('grid.share', { name: project.name })}
          subtitle={`${platformName(project.platform)} · ${project.bundle_id}`}
          projectUrl={project.project_url}
          buildUrl={project.latest_install_url}
          defaultMode="project"
          passwordProtected={project.password_protected}
          close={() => setSharingProject(false)}
        />
      ) : null}
    </div>
  )
}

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

function Builds({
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

function BuildDetailModal({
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

function Tokens({ project, client }: ProjectProps) {
  const { t } = useTranslation()
  const [page, setPage] = useState(0)
  const [revision, reload] = useState(0)
  const [issuing, setIssuing] = useState(false)
  const [secret, setSecret] = useState('')
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState('')
  const { notify } = useToast()

  // Only supplies public_base_url for the snippets; the page falls back to this origin when it is unavailable.
  const settings = useSystemSettings(client)
  const serverUrl = settings.data?.public_base_url || window.location.origin
  const ext = project.platform === platforms.ios ? 'App.ipa' : 'App.apk'

  const loadTokens = useCallback(async (signal: AbortSignal) => {
    const { data } = await client.v1.projectsTokensList(project.id, { page, page_size: pageSize }, { signal })
    if (!data?.data) throw new Error(i18next.t('error.requestFailed'))
    return {
      ...data.data,
      tokens: data.data.tokens?.filter((token): token is Distributionv1Token & { id: string } => !!token.id),
    }
  }, [client, project.id, page])
  const results = useRequest(loadTokens, revision)
  const tokens = results.data?.tokens

  function close() {
    setIssuing(false)
    setSecret('')
    setError('')
  }

  async function create(event: FormEvent<HTMLFormElement>) {
    event.preventDefault()
    setError('')
    setBusy(true)
    try {
      const { data } = await client.v1.projectsTokensCreate(project.id, { name: String(new FormData(event.currentTarget).get('name')).trim() })
      if (!data.data?.secret) throw new Error(t('tokens.noSecret'))
      setSecret(data.data.secret)
      setPage(0)
      reload(value => value + 1)
    } catch (err) {
      setError(errorMessage(err))
    } finally {
      setBusy(false)
    }
  }

  async function revoke(id: string) {
    setError('')
    setBusy(true)
    try {
      await client.v1.tokensDelete(id)
      if (page > 0 && tokens?.length === 1) setPage(page - 1)
      reload(value => value + 1)
      notify(t('tokens.revoked'))
    } catch (err) {
      setError(errorMessage(err))
    } finally {
      setBusy(false)
    }
  }

  const cliSnippet = (tokenValue: string) =>
    `APDS_SERVER="${serverUrl}" \\\nAPDS_TOKEN="${tokenValue}" \\\napds upload --notes "Release build" ./path/to/${ext}`

  const ghActionsSnippet = `- name: Upload build to APDS\n  env:\n    APDS_SERVER: ${serverUrl}\n    APDS_TOKEN: \${{ secrets.APDS_TOKEN }}\n    APDS_NOTES: \${{ github.event.head_commit.message }}\n  run: apds upload --notes "$APDS_NOTES" ./dist/${ext}`

  return (
    <div className="flex min-w-0 flex-col gap-5">
      <Card className="gap-0 pb-0">
        <CardHeader className="flex flex-wrap items-start justify-between gap-3 pb-4">
          <div className="space-y-1">
            <CardTitle role="heading" aria-level={2}>{t('tokens.title')}</CardTitle>
            <CardDescription>{t('tokens.desc')}</CardDescription>
          </div>
          <Button variant="outline" disabled={busy} onClick={() => { setError(''); setIssuing(true) }}>
            <Plus />{t('tokens.issue')}
          </Button>
        </CardHeader>
        {error && !issuing ? <CardContent className="pb-4"><ErrorAlert message={error} /></CardContent> : null}
        {!tokens?.length ? (
          <ListState
            loadingLabel={t('tokens.loading')}
            error={results.error}
            retry={() => reload(value => value + 1)}
            loading={results.loading}
            icon={KeyRound}
            title={t('tokens.none')}
            description={t('tokens.noneHint')}
          />
        ) : null}
        {tokens?.length ? (
          <div tabIndex={0} role="region" aria-label={t('tokens.listAria')} className="overflow-x-auto">
            <Table>
              <TableHeader className="border-t bg-muted/45">
                <TableRow>
                  <TableHead className="pl-4 sm:pl-6">{t('tokens.col.name')}</TableHead>
                  <TableHead>{t('tokens.col.prefix')}</TableHead>
                  <TableHead className="hidden sm:table-cell">{t('detail.createdAt')}</TableHead>
                  <TableHead className="hidden md:table-cell">{t('tokens.col.lastUsed')}</TableHead>
                  <TableHead className="pr-4 text-right sm:pr-6">{t('builds.col.actions')}</TableHead>
                </TableRow>
              </TableHeader>
              <TableBody>
                {tokens.map(token => (
                  <TableRow key={token.id}>
                    <TableCell className="py-3 pl-4 font-medium whitespace-normal wrap-anywhere sm:pl-6">{token.name}</TableCell>
                    <TableCell><code className="font-mono text-xs text-muted-foreground">{token.prefix}…</code></TableCell>
                    <TableCell className="hidden text-muted-foreground tabular-nums sm:table-cell">
                      {formatDate(token.created_at?.seconds)}
                    </TableCell>
                    <TableCell className="hidden text-muted-foreground tabular-nums md:table-cell">
                      {token.last_used_at?.seconds ? formatRelative(token.last_used_at.seconds) : t('tokens.neverUsed')}
                    </TableCell>
                    <TableCell className="pr-3 text-right sm:pr-4">
                      <ConfirmAction
                        label={t('tokens.revoke')}
                        title={t('tokens.revokeTitle')}
                        description={t('tokens.revokeDesc')}
                        disabled={busy}
                        onConfirm={() => revoke(token.id)}
                      />
                    </TableCell>
                  </TableRow>
                ))}
              </TableBody>
            </Table>
          </div>
        ) : null}
        {results.data ? <Pagination page={page} pages={results.data.total_page ?? 0} total={results.data.total_size} setPage={setPage} /> : null}
      </Card>

      <Card>
        <CardHeader>
          <CardTitle role="heading" aria-level={3} className="flex items-center gap-2 text-base">
            <Terminal className="size-4 text-muted-foreground" />{t('tokens.cli.title')}
          </CardTitle>
          <CardDescription>{t('tokens.cli.desc')}</CardDescription>
        </CardHeader>
        <CardContent className="grid gap-3 lg:grid-cols-2">
          <CodeBlock label={t('tokens.cli.shell')} code={cliSnippet('<YOUR_PROJECT_TOKEN>')} />
          <CodeBlock label={t('tokens.cli.github')} code={ghActionsSnippet} />
        </CardContent>
      </Card>

      {issuing ? (
        <Modal
          title={secret ? t('tokens.modal.issued') : t('tokens.modal.issue')}
          description={secret ? t('tokens.modal.copyNow') : undefined}
          close={close}
          busy={busy}
          className={secret ? 'sm:max-w-lg' : undefined}
        >
          {secret ? (
            <div className="grid gap-4">
              <CopyField label={t('tokens.secretLabel')} value={secret} />
              <CodeBlock label={t('tokens.cliCommand')} code={cliSnippet(secret)} />
              <DialogFooter><Button onClick={close}>{t('common.done')}</Button></DialogFooter>
            </div>
          ) : (
            <form className="grid gap-4" onSubmit={create}>
              <div className="grid gap-2">
                <Label htmlFor="token-name">{t('tokens.name')}</Label>
                <Input id="token-name" name="name" placeholder={t('tokens.namePlaceholder')} required maxLength={64} pattern="[A-Za-z0-9._\-]+" autoFocus />
                <p className="text-xs text-muted-foreground">{t('tokens.nameHint')}</p>
              </div>
              {error ? <ErrorAlert message={error} /> : null}
              <DialogFooter>
                <Button variant="outline" type="button" onClick={close} disabled={busy}>{t('common.cancel')}</Button>
                <Button type="submit" disabled={busy}>{busy ? t('tokens.issuing') : t('tokens.confirmIssue')}</Button>
              </DialogFooter>
            </form>
          )}
        </Modal>
      ) : null}
    </div>
  )
}

function ProjectSettings({
  project,
  client,
  onChanged,
  onDeleted,
  onRefreshProjects,
}: Omit<DetailProps, 'tab'>) {
  const { t } = useTranslation()
  const { notify } = useToast()

  // General + retention + webhook state
  const [name, setName] = useState(project.name ?? '')
  const [description, setDescription] = useState(project.description ?? '')
  const [slug, setSlug] = useState(project.slug ?? '')
  const [maxBuilds, setMaxBuilds] = useState(String(project.max_builds ?? 0))
  const [webhookUrl, setWebhookUrl] = useState(project.webhook_url ?? '')
  const [webhookSecret, setWebhookSecret] = useState('')
  const [clearSecret, setClearSecret] = useState(false)
  const [savingMeta, setSavingMeta] = useState(false)
  const [metaError, setMetaError] = useState('')

  // Webhook test state
  const [testingWebhook, setTestingWebhook] = useState(false)
  const [webhookResult, setWebhookResult] = useState<Distributionv1TestProjectWebhookResponse>()
  const [webhookError, setWebhookError] = useState('')

  // Access state
  const [locked, setLocked] = useState(!!project.password_protected)
  const [savingAccess, setSavingAccess] = useState(false)
  const [accessError, setAccessError] = useState('')

  // Delete state
  const [forceDelete, setForceDelete] = useState(false)
  const [deleting, setDeleting] = useState(false)
  const [deleteError, setDeleteError] = useState('')

  async function saveGeneralAndWebhook(event: FormEvent<HTMLFormElement>) {
    event.preventDefault()
    setSavingMeta(true)
    setMetaError('')
    const parsedMax = Number.parseInt(maxBuilds.trim() || '0', 10)
    try {
      const { data } = await client.v1.projectsUpdate(project.id, {
        name: name.trim(),
        description: description.trim(),
        slug: slug.trim().toLowerCase(),
        max_builds: Number.isFinite(parsedMax) && parsedMax > 0 ? parsedMax : 0,
        webhook_url: webhookUrl.trim(),
        webhook_secret: webhookSecret,
        clear_webhook_secret: clearSecret,
      })
      const updated = data.data?.project
      if (!updated) throw new Error(t('psettings.noUpdated'))
      onChanged({ ...updated, id: project.id })
      setWebhookSecret('')
      setClearSecret(false)
      onRefreshProjects()
      notify(t('psettings.saved'))
    } catch (err) {
      setMetaError(errorMessage(err))
    } finally {
      setSavingMeta(false)
    }
  }

  async function testWebhook() {
    setTestingWebhook(true)
    setWebhookError('')
    setWebhookResult(undefined)
    try {
      const { data } = await client.v1.projectsWebhookTestCreate(project.id, {
        webhook_url: webhookUrl.trim(),
        webhook_secret: webhookSecret,
      })
      if (data.data) {
        setWebhookResult(data.data)
        notify(t('psettings.webhookOk', { status: data.data.status_code }))
      }
    } catch (err) {
      setWebhookError(errorMessage(err))
    } finally {
      setTestingWebhook(false)
    }
  }

  async function saveAccess(event: FormEvent<HTMLFormElement>) {
    event.preventDefault()
    const form = event.currentTarget
    const password = locked ? String(new FormData(form).get('password')) : ''
    setSavingAccess(true)
    setAccessError('')
    try {
      const { data } = await client.v1.projectsAccessUpdate(project.id, { password })
      const updated = data.data?.project
      if (!updated) throw new Error(t('psettings.noUpdated'))
      onChanged({ ...updated, id: project.id })
      form.reset()
      notify(t('psettings.accessUpdated'))
    } catch (err) {
      setAccessError(errorMessage(err))
    } finally {
      setSavingAccess(false)
    }
  }

  async function removeProject() {
    setDeleting(true)
    setDeleteError('')
    try {
      await client.v1.projectsDelete(project.id, forceDelete ? { force: true } : undefined)
      notify(t('psettings.deleted', { name: project.name }))
      onDeleted()
    } catch (err) {
      setDeleteError(errorMessage(err))
    } finally {
      setDeleting(false)
    }
  }

  return (
    <div className="grid items-start gap-5 lg:grid-cols-[minmax(0,1fr)_minmax(21rem,34%)]">
      <form className="min-w-0" onSubmit={saveGeneralAndWebhook}>
        <Card>
          <CardHeader>
            <CardTitle role="heading" aria-level={2} className="flex items-center gap-2">
              <Settings2 className="size-4 text-primary" />{t('psettings.basics')}
            </CardTitle>
          </CardHeader>
          <CardContent className="grid grid-cols-1 gap-4">
            <div className="grid items-start gap-4 sm:grid-cols-2">
              <div className="grid gap-2">
                <Label htmlFor="edit-project-name">{t('form.projectName')}</Label>
                <Input id="edit-project-name" value={name} onChange={e => setName(e.target.value)} maxLength={100} required />
              </div>
              <div className="grid gap-2">
                <Label htmlFor="edit-project-slug">{t('psettings.slug')}</Label>
                <InputGroup>
                  <InputGroupAddon className="font-mono">/p/</InputGroupAddon>
                  <InputGroupInput
                    id="edit-project-slug"
                    value={slug}
                    onChange={e => setSlug(e.target.value.toLowerCase())}
                    pattern="[a-z0-9]([a-z0-9\-]{0,62}[a-z0-9])?"
                    maxLength={64}
                    required
                    className="font-mono"
                  />
                </InputGroup>
              </div>
            </div>
            <div className="grid gap-2">
              <Label htmlFor="edit-project-desc">{t('form.description')}</Label>
              <Textarea
                id="edit-project-desc"
                rows={2}
                maxLength={500}
                value={description}
                onChange={e => setDescription(e.target.value)}
                placeholder={t('psettings.descPlaceholder')}
              />
            </div>
            <div className="flex flex-col gap-3 border-t pt-4 sm:flex-row sm:items-center sm:justify-between">
              <div className="flex flex-col gap-1.5">
                <Label htmlFor="edit-max-builds">{t('psettings.maxBuilds')}</Label>
                <p id="retention-hint" className="text-xs leading-5 text-muted-foreground">{t('psettings.maxBuildsHint')}</p>
              </div>
              <Input
                id="edit-max-builds"
                aria-describedby="retention-hint"
                type="number"
                min={0}
                max={maxKeepLatest}
                value={maxBuilds}
                onChange={e => setMaxBuilds(e.target.value)}
                className="sm:w-24 sm:shrink-0"
              />
            </div>
          </CardContent>
          <CardHeader className="rounded-none border-t pt-5">
            <CardTitle role="heading" aria-level={2} className="flex items-center gap-2">
              <Webhook className="size-4 text-primary" />{t('psettings.webhook.title')}
            </CardTitle>
            <CardDescription>
              <Trans i18nKey="psettings.webhook.desc" components={{ code: <code className="font-mono text-xs" /> }} />
            </CardDescription>
          </CardHeader>
          <CardContent className="grid grid-cols-1 gap-4">
            <div className="grid gap-2">
              <Label htmlFor="webhook-url">{t('psettings.webhook.url')}</Label>
              <Input
                id="webhook-url"
                type="url"
                value={webhookUrl}
                onChange={e => setWebhookUrl(e.target.value)}
                placeholder="https://example.com/hooks/apds"
                maxLength={1024}
                className="font-mono text-xs"
              />
            </div>
            <div className="grid gap-2">
              <div className="flex items-center justify-between gap-2">
                <Label htmlFor="webhook-secret">{t('psettings.webhook.secret')}</Label>
                {project.webhook_secret_configured ? (
                  <Badge variant="secondary" className="font-normal">{t('psettings.webhook.secretConfigured')}</Badge>
                ) : null}
              </div>
              <Input
                id="webhook-secret"
                type="password"
                autoComplete="new-password"
                value={webhookSecret}
                disabled={clearSecret}
                onChange={e => setWebhookSecret(e.target.value)}
                placeholder={project.webhook_secret_configured ? t('psettings.webhook.secretKeep') : t('psettings.webhook.secretNew')}
                maxLength={256}
              />
              {project.webhook_secret_configured ? (
                <label className="flex cursor-pointer items-center gap-2 text-xs text-muted-foreground">
                  <input
                    type="checkbox"
                    checked={clearSecret}
                    onChange={e => {
                      setClearSecret(e.target.checked)
                      if (e.target.checked) setWebhookSecret('')
                    }}
                    className="size-3.5 rounded border-input accent-primary"
                  />
                  {t('psettings.webhook.clearSecret')}
                </label>
              ) : null}
              {clearSecret ? <p className="text-xs text-muted-foreground">{t('psettings.webhook.testClearHint')}</p> : null}
            </div>

            {webhookResult ? (
              <div className="min-w-0 rounded-lg border bg-muted/35 p-3 text-xs">
                <p className="flex items-center gap-1.5 font-medium text-primary">
                  <CheckCircle2 className="size-3.5" />
                  {t('psettings.webhook.testOk', { status: webhookResult.status_code, ms: webhookResult.duration_ms ?? 0 })}
                </p>
                {webhookResult.response_snippet ? (
                  <pre className="mt-2 overflow-x-auto rounded bg-background p-2 font-mono text-[11px] text-muted-foreground">
                    {webhookResult.response_snippet}
                  </pre>
                ) : null}
              </div>
            ) : null}
            {webhookError ? <ErrorAlert message={webhookError} /> : null}
            {metaError ? <ErrorAlert message={metaError} /> : null}

            <div className="flex flex-col gap-2 border-t pt-4 sm:flex-row sm:justify-between">
              <Button type="submit" className="h-auto min-h-9 whitespace-normal" disabled={savingMeta}>
                {savingMeta ? <Loader2 className="motion-safe:animate-spin" /> : null}
                {savingMeta ? t('psettings.saveMeta') : t('psettings.saveMetaBtn')}
              </Button>
              <Button
                type="button"
                variant="outline"
                disabled={testingWebhook || clearSecret || !webhookUrl.trim()}
                onClick={testWebhook}
              >
                {testingWebhook ? <Loader2 className="motion-safe:animate-spin" /> : <Send />}
                {testingWebhook ? t('psettings.sending') : t('psettings.sendTest')}
              </Button>
            </div>
          </CardContent>
        </Card>
      </form>

      <div className="flex min-w-0 flex-col gap-5">
        <Card>
          <CardHeader>
            <CardTitle role="heading" aria-level={2} className="flex items-center gap-2">
              <ShieldCheck className="size-4 text-primary" />{t('psettings.access.title')}
            </CardTitle>
            <CardDescription>{t('psettings.access.desc')}</CardDescription>
          </CardHeader>
          <CardContent>
            <form className="grid gap-4" onSubmit={saveAccess}>
              <fieldset className="grid gap-2">
                <legend className="mb-2 text-sm font-medium">{t('psettings.access.method')}</legend>
                <RadioGroup
                  name="download-access"
                  value={locked ? 'protected' : 'public'}
                  onValueChange={value => setLocked(value === 'protected')}
                  className="gap-2 sm:grid-cols-2 lg:grid-cols-1"
                >
                  <Label className="flex cursor-pointer items-start gap-3 rounded-lg border p-3 has-data-[state=checked]:border-primary/55 has-data-[state=checked]:bg-secondary/50">
                    <RadioGroupItem className="mt-0.5" value="public" />
                    <span className="grid gap-1">
                      <span className="font-medium">{t('psettings.access.public')}</span>
                      <span className="text-xs leading-5 font-normal text-muted-foreground">{t('psettings.access.publicHint')}</span>
                    </span>
                  </Label>
                  <Label className="flex cursor-pointer items-start gap-3 rounded-lg border p-3 has-data-[state=checked]:border-primary/55 has-data-[state=checked]:bg-secondary/50">
                    <RadioGroupItem className="mt-0.5" value="protected" />
                    <span className="grid gap-1">
                      <span className="font-medium">{t('ui.protected')}</span>
                      <span className="text-xs leading-5 font-normal text-muted-foreground">{t('psettings.access.protectedHint')}</span>
                    </span>
                  </Label>
                </RadioGroup>
              </fieldset>
              {locked ? (
                <div className="grid gap-2 sm:max-w-sm">
                  <Label htmlFor="download-password">{project.password_protected ? t('psettings.access.newPassword') : t('form.password')}</Label>
                  <Input id="download-password" name="password" type="password" autoComplete="new-password" required minLength={passwordMinLength} maxLength={passwordMaxLength} placeholder={t('form.passwordPlaceholder')} />
                </div>
              ) : null}
              {accessError ? <ErrorAlert message={accessError} /> : null}
              <Button type="submit" className="w-full" disabled={savingAccess || (!locked && !project.password_protected)}>
                {savingAccess ? t('psettings.saveMeta') : t('psettings.access.save')}
              </Button>
            </form>
          </CardContent>
        </Card>

        <Card className="ring-destructive/25">
          <CardHeader>
            <CardTitle role="heading" aria-level={2} className="flex items-center gap-2 text-destructive">
              <Trash2 className="size-4" />{t('psettings.danger.title')}
            </CardTitle>
            <CardDescription>{t('psettings.danger.desc')}</CardDescription>
          </CardHeader>
          <CardContent className="items-start gap-4">
            <label className="flex cursor-pointer items-start gap-2.5 text-sm">
              <input
                type="checkbox"
                checked={forceDelete}
                onChange={e => setForceDelete(e.target.checked)}
                className="mt-0.5 size-4 rounded border-input accent-destructive"
              />
              <span className="text-muted-foreground">
                {t('psettings.danger.alsoBuilds', { count: project.build_count ?? 0 })}
              </span>
            </label>
            {deleteError ? <ErrorAlert message={deleteError} /> : null}
            <ConfirmAction
              label={t('psettings.danger.title')}
              variant="destructive"
              title={t('psettings.danger.confirmTitle', { name: project.name })}
              description={forceDelete
                ? t('psettings.danger.forceDesc')
                : t('psettings.danger.safeDesc')}
              disabled={deleting}
              onConfirm={removeProject}
            />
          </CardContent>
        </Card>
      </div>
    </div>
  )
}
