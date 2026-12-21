import { useTranslation } from 'react-i18next'
import { memo, useCallback, useDeferredValue, useEffect, useMemo, useRef, useState } from 'react'
import type { FormEvent } from 'react'
import {
  ArrowUpRight, Boxes, Clock3, Download, HardDrive, Layers,
  Plus, QrCode, Search, SearchX, Upload,
} from 'lucide-react'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Card, CardContent, CardFooter, CardHeader, CardTitle } from '@/components/ui/card'
import { DialogFooter } from '@/components/ui/dialog'
import { Empty, EmptyContent, EmptyDescription, EmptyHeader, EmptyMedia, EmptyTitle } from '@/components/ui/empty'
import { Input } from '@/components/ui/input'
import { InputGroup, InputGroupAddon, InputGroupInput } from '@/components/ui/input-group'
import { Label } from '@/components/ui/label'
import { Select, SelectContent, SelectGroup, SelectItem, SelectTrigger, SelectValue } from '@/components/ui/select'
import { Textarea } from '@/components/ui/textarea'
import { cn } from '@/lib/utils'
import type { Api, Distributionv1GetSystemOverviewResponse } from './api/swagger/Api'
import {
  errorMessage, fileSize, formatRelative, formatVersion, intlLocale, maxKeepLatest, passwordMaxLength, passwordMinLength,
  platformName, platforms, validatePackageFile,
} from './console'
import type { Project, ProjectFilters, ProjectSort } from './console'
import { useToast } from './toast-context'
import { AccessBadge, AppIcon, ErrorAlert, Metrics, Modal } from './ui'
import { ShareModal } from './ShareLinks'
import QuickUploadDialog from './QuickUploadDialog'
import UploadDialog from './UploadDialog'

type DialogState =
  | { kind: 'create' }
  | { kind: 'quick-upload'; file?: File }
  | { kind: 'upload'; project?: Project }
  | { kind: 'share'; title: string; subtitle?: string; projectUrl?: string; buildUrl?: string; defaultMode?: 'project' | 'build'; passwordProtected?: boolean }

export default function ProjectGrid({
  projects,
  overview,
  overviewError,
  overviewLoading,
  client,
  filters,
  onFilters,
  missing,
  onCreated,
  onRefresh,
}: {
  projects: Project[]
  overview?: Distributionv1GetSystemOverviewResponse
  overviewError?: string
  overviewLoading: boolean
  client: Api<never>
  filters: ProjectFilters
  onFilters: (filters: ProjectFilters) => void
  missing: boolean
  onCreated: (project: Project) => void
  onRefresh: () => void
}) {
  const { t } = useTranslation()
  const [dialog, setDialog] = useState<DialogState>()
  const [pageDragging, setPageDragging] = useState(false)
  const [heroDragging, setHeroDragging] = useState(false)
  const dragDepthRef = useRef(0)
  const { notify } = useToast()
  const { query, platform, sort } = filters
  const search = useDeferredValue(query.trim().toLowerCase())

  const selectPackage = useCallback((files?: FileList | null) => {
    if (!files?.length) return
    const error = files.length > 1 ? t('grid.dropSingle') : validatePackageFile(files[0])
    if (error) {
      notify(error, 'error')
      return
    }
    setDialog({ kind: 'quick-upload', file: files[0] })
  }, [notify, t])

  useEffect(() => {
    function hasFiles(event: DragEvent) {
      return Array.from(event.dataTransfer?.types ?? []).includes('Files')
    }
    function onDragEnter(event: DragEvent) {
      if (dialog || !hasFiles(event)) return
      event.preventDefault()
      dragDepthRef.current += 1
      setPageDragging(true)
    }
    function onDragOver(event: DragEvent) {
      if (dialog || !hasFiles(event)) return
      event.preventDefault()
      if (event.dataTransfer) event.dataTransfer.dropEffect = 'copy'
    }
    function onDragLeave(event: DragEvent) {
      if (dialog || !hasFiles(event)) return
      dragDepthRef.current = Math.max(0, dragDepthRef.current - 1)
      if (dragDepthRef.current === 0) setPageDragging(false)
    }
    function onDrop(event: DragEvent) {
      if (dialog || !hasFiles(event)) return
      event.preventDefault()
      dragDepthRef.current = 0
      setPageDragging(false)
      setHeroDragging(false)
      selectPackage(event.dataTransfer?.files)
    }
    window.addEventListener('dragenter', onDragEnter)
    window.addEventListener('dragover', onDragOver)
    window.addEventListener('dragleave', onDragLeave)
    window.addEventListener('drop', onDrop)
    return () => {
      window.removeEventListener('dragenter', onDragEnter)
      window.removeEventListener('dragover', onDragOver)
      window.removeEventListener('dragleave', onDragLeave)
      window.removeEventListener('drop', onDrop)
    }
  }, [dialog, selectPackage])

  const platformCounts = useMemo(() => {
    let ios = 0
    let android = 0
    for (const p of projects) {
      if (p.platform === platforms.ios) ios++
      else if (p.platform === platforms.android) android++
    }
    return { ios, android }
  }, [projects])

  const visible = useMemo(() => {
    const filtered = projects.filter(project =>
      (!platform || project.platform === platforms[platform]) &&
      (!search ||
        project.name?.toLowerCase().includes(search) ||
        project.bundle_id?.toLowerCase().includes(search) ||
        project.slug?.toLowerCase().includes(search) ||
        project.description?.toLowerCase().includes(search)),
    )
    return filtered.sort((a, b) => {
      if (sort === 'builds') return (b.build_count ?? 0) - (a.build_count ?? 0)
      if (sort === 'downloads') return (b.total_downloads ?? 0) - (a.total_downloads ?? 0)
      if (sort === 'updated') {
        const aTime = a.latest_build?.created_at?.seconds ?? a.updated_at?.seconds ?? 0
        const bTime = b.latest_build?.created_at?.seconds ?? b.updated_at?.seconds ?? 0
        if (bTime !== aTime) return bTime - aTime
      }
      return (a.name ?? '').localeCompare(b.name ?? '', intlLocale())
    })
  }, [projects, platform, search, sort])

  const recentBuilds = useMemo(() => {
    const recent = overview?.recent_builds?.filter(item => item.build?.upload_id).slice(0, 4) ?? []
    return recent.map(item => ({ ...item, project: projects.find(p => p.id === item.project_id) }))
  }, [overview, projects])

  return (
    <div className="flex flex-col gap-5 sm:gap-6">
      <div className="flex flex-col gap-4 md:flex-row md:items-center md:justify-between">
        <div className="flex flex-col gap-1">
          <h1 className="text-2xl leading-tight font-semibold tracking-tight sm:text-3xl">{t('nav.dashboard')}</h1>
          <p className="text-sm text-muted-foreground">{t('grid.subtitle')}</p>
        </div>
        <div className="flex shrink-0 flex-wrap items-center gap-2 max-md:*:flex-1 max-sm:*:px-2">
          <Button variant="outline" onClick={() => setDialog({ kind: 'create' })}>
            <Plus data-icon="inline-start" />{t('grid.newProject')}
          </Button>
          <Button onClick={() => setDialog({ kind: 'quick-upload' })}>
            <Upload data-icon="inline-start" />{t('grid.uploadPackage')}
          </Button>
        </div>
      </div>

      {missing ? <ErrorAlert message={t('grid.notFound')} /> : null}

      {overviewError ? <ErrorAlert message={overviewError} retry={onRefresh} /> : null}
      {overview?.disk_low ? <ErrorAlert message={t('disk.low', { free: fileSize(overview.disk_free_bytes ?? 0) })} /> : null}
      {projects.length > 0 ? (
        <Metrics
          label={t('grid.overview')}
          loading={overviewLoading}
          items={[
            {
              icon: Layers, label: t('metric.projects'), value: overview?.project_count ?? projects.length,
              hint: `iOS ${platformCounts.ios} · Android ${platformCounts.android}`,
            },
            {
              icon: Boxes, label: t('grid.stat.builds'), value: overview ? overview.ready_build_count ?? 0 : '—',
              hint: overview && (overview.pending_build_count ? t('grid.stat.pending', { count: overview.pending_build_count }) : t('grid.stat.healthy')),
            },
            { icon: Download, label: t('metric.downloads'), value: overview ? overview.total_downloads ?? 0 : '—', hint: t('grid.stat.downloadsHint') },
            { icon: HardDrive, label: t('grid.stat.storage'), value: overview ? fileSize(overview.total_file_size ?? 0) : '—', hint: overview?.disk_total_bytes
              ? t('disk.free', { free: fileSize(overview.disk_free_bytes ?? 0), total: fileSize(overview.disk_total_bytes) })
              : t('grid.stat.storageHint') },
          ]}
        />
      ) : null}

      {projects.length ? (
        <div className={cn('grid items-start gap-5', recentBuilds.length && 'xl:grid-cols-[minmax(0,1fr)_20rem]')}>
          <section aria-label={t('grid.list')} className="flex min-w-0 flex-col gap-4">
            <div className="flex flex-wrap items-center justify-between gap-3">
              <div className="flex items-center gap-2">
                <h2 className="text-lg font-semibold tracking-tight">{t('grid.list')}</h2>
                <Badge variant="outline" aria-label={t('grid.projectCount', { count: projects.length })}>{projects.length}</Badge>
              </div>
              <div className="flex flex-wrap items-center gap-2 max-md:w-full">
                <InputGroup className="w-full bg-card sm:min-w-52 sm:flex-1 md:w-64 md:flex-none">
                  <InputGroupAddon><Search /></InputGroupAddon>
                  <InputGroupInput
                    aria-label={t('grid.search')}
                    placeholder={t('grid.searchPlaceholder')}
                    type="search"
                    value={query}
                    onChange={event => onFilters({ ...filters, query: event.target.value })}
                  />
                </InputGroup>
                <Select
                  value={platform || 'all'}
                  onValueChange={value => onFilters({ ...filters, platform: value === 'ios' || value === 'android' ? value : '' })}
                >
                  <SelectTrigger aria-label={t('grid.filterPlatform')} className="min-w-0 flex-1 bg-card sm:w-36 sm:flex-none"><SelectValue /></SelectTrigger>
                  <SelectContent>
                    <SelectGroup>
                      <SelectItem value="all">{t('grid.allPlatforms')}</SelectItem>
                      <SelectItem value="ios">iOS</SelectItem>
                      <SelectItem value="android">Android</SelectItem>
                    </SelectGroup>
                  </SelectContent>
                </Select>
                <Select
                  value={sort}
                  onValueChange={value => onFilters({ ...filters, sort: value as ProjectSort })}
                >
                  <SelectTrigger aria-label={t('grid.sortBy')} className="min-w-0 flex-[1.15] bg-card sm:w-42 sm:flex-none"><SelectValue /></SelectTrigger>
                  <SelectContent>
                    <SelectGroup>
                      <SelectItem value="updated">{t('grid.sort.updated')}</SelectItem>
                      <SelectItem value="name">{t('grid.sort.name')}</SelectItem>
                      <SelectItem value="builds">{t('grid.sort.builds')}</SelectItem>
                      <SelectItem value="downloads">{t('grid.sort.downloads')}</SelectItem>
                    </SelectGroup>
                  </SelectContent>
                </Select>
              </div>
            </div>
            {search || platform ? (
              <p className="text-sm text-muted-foreground tabular-nums" role="status">
                {t('grid.matches', { visible: visible.length, total: projects.length })}
              </p>
            ) : null}

            {visible.length ? (
              <ul className={cn('grid gap-4 sm:grid-cols-2 lg:grid-cols-3', recentBuilds.length && 'xl:grid-cols-2')}>
                {visible.map(project => <ProjectCard key={project.id} project={project} setDialog={setDialog} />)}
              </ul>
            ) : (
              <Card>
                <Empty>
                  <EmptyHeader>
                    <EmptyMedia variant="icon"><SearchX /></EmptyMedia>
                    <EmptyTitle>{t('grid.noMatch')}</EmptyTitle>
                    <EmptyDescription>{t('grid.noMatchHint')}</EmptyDescription>
                  </EmptyHeader>
                  <EmptyContent>
                    <Button variant="outline" onClick={() => onFilters({ query: '', platform: '', sort })}>{t('grid.clearFilters')}</Button>
                  </EmptyContent>
                </Empty>
              </Card>
            )}
          </section>

          {recentBuilds.length ? (
            <Card>
              <CardHeader>
                <CardTitle role="heading" aria-level={2} className="flex items-center gap-2">
                  <Clock3 className="size-4 text-primary" />
                  {t('grid.recent.title')}
                </CardTitle>
              </CardHeader>
              <CardContent>
                <ul className="divide-y">
                  {recentBuilds.map(item => {
                    const build = item.build
                    const id = build?.upload_id
                    if (!id) return null
                    const proj = item.project
                    return (
                      <li
                        key={id}
                        className="flex min-w-0 items-center gap-3 py-4 first:pt-0 last:pb-0"
                      >
                        <AppIcon iconUrl={build.icon_url} platform={build.platform} alt={item.project_name ?? ''} size="sm" />
                        <div className="min-w-0 flex-1">
                          <div className="flex min-w-0 flex-col items-start gap-0.5">
                            <a
                              href={`#projects/${item.project_id}`}
                              className="max-w-full truncate text-sm font-medium hover:underline"
                            >
                              {item.project_name}
                            </a>
                            <span className="max-w-full truncate font-mono text-xs text-muted-foreground">
                              {formatVersion(build.bundle_version, build.build_number)}
                            </span>
                          </div>
                          <p className="text-xs text-muted-foreground tabular-nums">
                            {platformName(build.platform)} · {fileSize(build.file_size ?? 0)} · {formatRelative(build.created_at?.seconds)}
                          </p>
                        </div>
                        {item.install_url ? (
                          <Button
                            variant="ghost"
                            size="icon-sm"
                            type="button"
                            className="shrink-0 text-muted-foreground hover:text-foreground"
                            aria-label={t('grid.shareItem', { name: item.project_name, version: formatVersion(build.bundle_version, build.build_number) })}
                            onClick={() => setDialog({
                              kind: 'share',
                              title: t('grid.share', { name: item.project_name }),
                              subtitle: `${formatVersion(build.bundle_version, build.build_number)} · ${platformName(build.platform)}`,
                              buildUrl: item.install_url,
                              projectUrl: proj?.project_url,
                              defaultMode: 'build',
                              passwordProtected: proj?.password_protected,
                            })}
                          >
                            <QrCode />
                          </Button>
                        ) : null}
                      </li>
                    )
                  })}
                </ul>
              </CardContent>
            </Card>
          ) : null}
        </div>
      ) : (
        <Card>
          <CardContent className="gap-4">
            <Label
              className={cn(
                'relative grid min-h-56 cursor-pointer place-items-center content-center gap-3 rounded-lg border border-dashed border-input bg-muted/25 px-4 py-10 text-center transition-colors hover:border-primary focus-within:ring-2 focus-within:ring-ring/50',
                heroDragging && 'border-primary bg-secondary',
              )}
              onDragOver={event => { event.preventDefault(); setHeroDragging(true) }}
              onDragLeave={() => setHeroDragging(false)}
            >
              <Input
                type="file"
                className="absolute inset-0 h-full cursor-pointer opacity-0"
                aria-label={t('grid.dropAria')}
                accept=".ipa,.apk"
                onChange={event => {
                  selectPackage(event.target.files)
                  event.target.value = ''
                }}
              />
              <span className="grid size-12 place-items-center rounded-xl bg-secondary text-secondary-foreground" aria-hidden="true">
                <Upload className="size-5" />
              </span>
              <div className="space-y-1">
                <p className="text-base font-semibold tracking-tight">{t('grid.emptyTitle')}</p>
                <p className="mx-auto max-w-md text-sm font-normal text-muted-foreground">
                  {t('grid.emptyDesc')}
                </p>
              </div>
            </Label>
            <Button
              variant="ghost"
              type="button"
              className="h-auto min-h-9 self-center whitespace-normal"
              onClick={() => setDialog({ kind: 'create' })}
            >
              <Plus data-icon="inline-start" />{t('grid.emptyManual')}
            </Button>
          </CardContent>
        </Card>
      )}

      {pageDragging && !dialog ? (
        <div
          className="pointer-events-none fixed inset-0 z-50 grid place-items-center bg-background/80 p-6 backdrop-blur-xs"
          aria-live="polite"
        >
          <div className="flex w-full max-w-lg flex-col items-center gap-3 rounded-2xl border-2 border-dashed border-foreground/50 bg-card/95 px-8 py-12 text-center shadow-lg">
            <span className="grid size-14 place-items-center rounded-2xl bg-primary text-primary-foreground shadow-sm">
              <Upload className="size-6" />
            </span>
            <div className="space-y-1">
              <p className="text-lg font-semibold tracking-tight">{t('grid.dropOverlayTitle')}</p>
              <p className="text-sm text-muted-foreground">{t('grid.dropOverlayHint')}</p>
            </div>
          </div>
        </div>
      ) : null}

      {dialog?.kind === 'create' ? (
        <NewProject
          client={client}
          close={() => setDialog(undefined)}
          onCreated={created => {
            setDialog(undefined)
            notify(t('grid.created', { name: created.name }))
            onCreated(created)
          }}
        />
      ) : null}

      {dialog?.kind === 'quick-upload' ? (
        <QuickUploadDialog
          client={client}
          initialFile={dialog.file}
          close={() => setDialog(undefined)}
          onPublished={onRefresh}
        />
      ) : null}

      {dialog?.kind === 'upload' ? (
        <UploadDialog
          client={client}
          projects={projects}
          initialProject={dialog.project}
          close={() => setDialog(undefined)}
          onUploaded={onRefresh}
        />
      ) : null}

      {dialog?.kind === 'share' ? (
        <ShareModal
          title={dialog.title}
          subtitle={dialog.subtitle}
          projectUrl={dialog.projectUrl}
          buildUrl={dialog.buildUrl}
          defaultMode={dialog.defaultMode}
          passwordProtected={dialog.passwordProtected}
          close={() => setDialog(undefined)}
        />
      ) : null}
    </div>
  )
}

const ProjectCard = memo(function ProjectCard({ project, setDialog }: {
  project: Project
  setDialog: (dialog: DialogState) => void
}) {
  const { t } = useTranslation()
  const latest = project.latest_build

  return (
    <li className="min-w-0">
      <Card className="h-full gap-0 pb-0 [contain-intrinsic-block-size:auto_15rem] [content-visibility:auto] transition-shadow hover:shadow-md hover:ring-primary/40 focus-within:ring-primary/50">
        <CardHeader className="gap-2 pb-3">
          <div className="flex min-w-0 items-start gap-3">
            <AppIcon iconUrl={latest?.icon_url} platform={project.platform} alt={project.name ?? ''} />
            <div className="flex min-w-0 flex-1 flex-col gap-1">
              <div className="flex flex-wrap items-center justify-between gap-1">
                <h3 className="max-w-full truncate text-base font-semibold tracking-tight">
                  <a className="rounded-sm hover:underline" href={`#projects/${project.id}`}>
                    {project.name}
                  </a>
                </h3>
                <AccessBadge protectedDownload={project.password_protected} />
              </div>
              <p className="truncate font-mono text-xs text-muted-foreground">
                {platformName(project.platform)} · {project.bundle_id}
              </p>
            </div>
          </div>
          {project.description ? (
            <p className="line-clamp-2 text-sm leading-5 text-muted-foreground wrap-anywhere">{project.description}</p>
          ) : null}
        </CardHeader>

        <CardContent className="mt-auto gap-3 pb-4">
          <div className="flex items-center justify-between gap-2 rounded-lg bg-muted/60 px-3 py-2.5 text-xs text-muted-foreground">
            {latest ? (
              <div className="min-w-0">
                <p className="truncate font-medium text-foreground tabular-nums">
                  {t('grid.latest', { version: formatVersion(latest.bundle_version, latest.build_number) })}
                </p>
                <p className="mt-0.5 truncate text-muted-foreground tabular-nums">
                  {fileSize(latest.file_size ?? 0)} · {formatRelative(latest.created_at?.seconds)}
                </p>
              </div>
            ) : <span>{t('grid.noBuilds')}</span>}
            {project.slug ? (
              <code title={`/p/${project.slug}`} className="max-w-1/2 truncate font-mono">
                /p/{project.slug}
              </code>
            ) : null}
          </div>

          <div className="flex flex-wrap items-center gap-x-4 gap-y-1 text-xs text-muted-foreground tabular-nums">
            <span><strong className="font-medium text-foreground">{project.build_count ?? 0}</strong> {t('grid.buildsUnit', { count: project.build_count ?? 0 })}</span>
            <span><strong className="font-medium text-foreground">{project.total_downloads ?? 0}</strong> {t('grid.downloadsUnit', { count: project.total_downloads ?? 0 })}</span>
            <span>{fileSize(project.total_file_size ?? 0)}</span>
          </div>
        </CardContent>

        <CardFooter className="flex-wrap justify-between gap-1 border-t px-2 py-2 sm:px-3 [.border-t]:pt-2">
          <Button asChild variant="ghost" size="sm">
            <a href={`#projects/${project.id}`} aria-label={t('grid.viewProject', { name: project.name })}>
              {t('grid.openProject')}<ArrowUpRight data-icon="inline-end" />
            </a>
          </Button>
          <div className="flex items-center gap-1.5">
            {project.project_url ? (
              <Button
                variant="ghost"
                size="icon-sm"
                type="button"
                title={t('grid.shareLink')}
                aria-label={t('grid.shareInstall', { name: project.name })}
                onClick={() => setDialog({
                  kind: 'share',
                  title: t('grid.share', { name: project.name }),
                  subtitle: `${platformName(project.platform)} · ${project.bundle_id}`,
                  projectUrl: project.project_url,
                  buildUrl: project.latest_install_url,
                  defaultMode: 'project',
                  passwordProtected: project.password_protected,
                })}
              >
                <QrCode />
              </Button>
            ) : null}
            <Button
              variant="outline"
              size="sm"
              type="button"
              aria-label={t('grid.uploadTo', { name: project.name })}
              onClick={() => setDialog({ kind: 'upload', project })}
            >
              <Upload data-icon="inline-start" />{t('grid.upload')}
            </Button>
          </div>
        </CardFooter>
      </Card>
    </li>
  )
})

function NewProject({ client, close, onCreated }: { client: Api<never>; close: () => void; onCreated: (project: Project) => void }) {
  const { t } = useTranslation()
  const [platform, setPlatform] = useState('')
  const [protectedDownload, setProtectedDownload] = useState(false)
  const [slug, setSlug] = useState('')
  const [error, setError] = useState('')
  const [busy, setBusy] = useState(false)

  async function create(event: FormEvent<HTMLFormElement>) {
    event.preventDefault()
    if (platform !== 'ios' && platform !== 'android') return
    const form = new FormData(event.currentTarget)
    const maxBuildsRaw = String(form.get('max_builds') ?? '').trim()
    const maxBuilds = maxBuildsRaw ? Number.parseInt(maxBuildsRaw, 10) : 0
    setBusy(true)
    setError('')
    try {
      const { data } = await client.v1.projectsCreate({
        name: String(form.get('name')).trim(),
        description: String(form.get('description') ?? '').trim(),
        slug: slug.trim().toLowerCase(),
        platform: platforms[platform],
        bundle_id: String(form.get('bundle')).trim(),
        password: protectedDownload ? String(form.get('password')) : '',
        max_builds: Number.isFinite(maxBuilds) && maxBuilds > 0 ? maxBuilds : 0,
      })
      const created = data.data?.project
      if (!created?.id) throw new Error(t('grid.createNoResult'))
      onCreated({ ...created, id: created.id })
    } catch (err) {
      setError(errorMessage(err))
    } finally {
      setBusy(false)
    }
  }

  return (
    <Modal title={t('grid.newProject')} description={t('grid.newDescription')} close={close} busy={busy} className="sm:max-w-xl">
      <form className="grid gap-4" onSubmit={create}>
        <div className="grid items-start gap-4 sm:grid-cols-2">
          <div className="grid gap-2">
            <Label htmlFor="project-name">{t('form.projectName')}</Label>
            <Input id="project-name" name="name" placeholder={t('form.namePlaceholder')} maxLength={100} required autoFocus />
          </div>
          <div className="grid gap-2">
            <Label htmlFor="project-platform">{t('form.platform')}</Label>
            <Select value={platform} onValueChange={setPlatform} required>
              <SelectTrigger id="project-platform" className="w-full"><SelectValue placeholder={t('form.platformPlaceholder')} /></SelectTrigger>
              <SelectContent>
                <SelectGroup>
                  <SelectItem value="ios">iOS (.ipa)</SelectItem>
                  <SelectItem value="android">Android (.apk)</SelectItem>
                </SelectGroup>
              </SelectContent>
            </Select>
          </div>
        </div>
        <div className="grid gap-2">
          <Label htmlFor="project-bundle">{t('form.bundleId')}</Label>
          <Input id="project-bundle" name="bundle" placeholder="com.example.app" pattern="[A-Za-z0-9._\-]+" maxLength={256} required className="font-mono" />
        </div>
        <div className="grid gap-2">
          <Label htmlFor="project-description">{t('form.description')} <span className="font-normal text-muted-foreground">{t('common.optional')}</span></Label>
          <Textarea id="project-description" name="description" rows={2} maxLength={500} placeholder={t('form.descriptionPlaceholder')} />
        </div>
        <div className="grid items-start gap-4 sm:grid-cols-2">
          <div className="grid gap-2">
            <Label htmlFor="project-slug">{t('form.slug')} <span className="font-normal text-muted-foreground">{t('common.optional')}</span></Label>
            <Input
              id="project-slug"
              name="slug"
              value={slug}
              onChange={event => setSlug(event.target.value.toLowerCase())}
              placeholder={t('form.slugPlaceholder')}
              pattern="[a-z0-9]([a-z0-9\-]{0,62}[a-z0-9])?"
              maxLength={64}
              className="font-mono text-xs"
            />
            <p className="font-mono text-xs text-muted-foreground wrap-anywhere">/p/{slug || t('form.slugAuto')}</p>
          </div>
          <div className="grid gap-2">
            <Label htmlFor="project-max-builds">{t('form.maxBuilds')} <span className="font-normal text-muted-foreground">{t('form.maxBuildsHint')}</span></Label>
            <Input id="project-max-builds" name="max_builds" type="number" min={0} max={maxKeepLatest} defaultValue={0} />
          </div>
        </div>
        <div className="grid gap-2">
          <Label htmlFor="project-access">{t('form.access')}</Label>
          <Select value={protectedDownload ? 'protected' : 'public'} onValueChange={value => setProtectedDownload(value === 'protected')}>
            <SelectTrigger id="project-access" className="w-full min-w-0 text-left whitespace-normal data-[size=default]:h-auto data-[size=default]:min-h-9"><SelectValue /></SelectTrigger>
            <SelectContent>
              <SelectGroup>
                <SelectItem value="public">{t('form.accessPublic')}</SelectItem>
                <SelectItem value="protected">{t('form.accessProtected')}</SelectItem>
              </SelectGroup>
            </SelectContent>
          </Select>
        </div>
        {protectedDownload ? (
          <div className="grid gap-2">
            <Label htmlFor="initial-password">{t('form.password')}</Label>
            <Input id="initial-password" name="password" type="password" autoComplete="new-password" minLength={passwordMinLength} maxLength={passwordMaxLength} required placeholder={t('form.passwordPlaceholder')} />
          </div>
        ) : null}
        {error ? <ErrorAlert message={error} /> : null}
        <DialogFooter>
          <Button variant="outline" type="button" disabled={busy} onClick={close}>{t('common.cancel')}</Button>
          <Button type="submit" disabled={!platform || busy}>{busy ? t('grid.creating') : t('grid.create')}</Button>
        </DialogFooter>
      </form>
    </Modal>
  )
}
