import { useEffect, useMemo, useRef, useState } from 'react'
import type { FormEvent } from 'react'
import {
  ArrowUpRight, Boxes, Clock3, Download, HardDrive, Layers,
  Plus, QrCode, Search, SearchX, Upload,
} from 'lucide-react'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Card, CardContent, CardFooter, CardHeader } from '@/components/ui/card'
import { DialogFooter } from '@/components/ui/dialog'
import { Empty, EmptyContent, EmptyDescription, EmptyHeader, EmptyMedia, EmptyTitle } from '@/components/ui/empty'
import { Input } from '@/components/ui/input'
import { InputGroup, InputGroupAddon, InputGroupInput } from '@/components/ui/input-group'
import { Label } from '@/components/ui/label'
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/components/ui/select'
import { Textarea } from '@/components/ui/textarea'
import { cn } from '@/lib/utils'
import type { Api, Distributionv1GetSystemOverviewResponse } from './api/swagger/Api'
import {
  errorMessage, fileSize, formatRelative, formatVersion, platformName, platforms, validatePackageFile,
} from './console'
import type { Project, ProjectFilters, ProjectSort } from './console'
import { useToast } from './toast-context'
import { AccessBadge, AppIcon, ErrorAlert, Modal, ShareModal } from './ui'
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
  client,
  filters,
  onFilters,
  missing,
  onCreated,
  onRefresh,
}: {
  projects: Project[]
  overview?: Distributionv1GetSystemOverviewResponse
  client: Api<never>
  filters: ProjectFilters
  onFilters: (filters: ProjectFilters) => void
  missing: boolean
  onCreated: (project: Project) => void
  onRefresh: () => void
}) {
  const [dialog, setDialog] = useState<DialogState>()
  const [pageDragging, setPageDragging] = useState(false)
  const [heroDragging, setHeroDragging] = useState(false)
  const dragDepthRef = useRef(0)
  const { notify } = useToast()
  const { query, platform, sort } = filters
  const search = query.trim().toLowerCase()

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
      const files = event.dataTransfer?.files
      if (!files || files.length === 0) return
      if (files.length > 1) {
        notify('仅支持单文件极速上传，请一次拖入一个 .ipa 或 .apk 文件。', 'error')
        return
      }
      const err = validatePackageFile(files[0])
      if (err) {
        notify(err, 'error')
        return
      }
      setDialog({ kind: 'quick-upload', file: files[0] })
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
  }, [dialog, notify])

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
      return (a.name ?? '').localeCompare(b.name ?? '', 'zh-CN')
    })
  }, [projects, platform, search, sort])

  const recentBuilds = overview?.recent_builds ?? []

  return (
    <div className="space-y-6">
      <div className="flex flex-wrap items-end justify-between gap-4">
        <div className="space-y-1">
          <div className="flex items-center gap-2.5">
            <h1 className="text-2xl leading-tight font-semibold tracking-tight sm:text-3xl">工作台</h1>
            {projects.length ? (
              <Badge variant="outline" className="bg-background tabular-nums" aria-label={`${projects.length} 个项目`}>
                {projects.length} 个项目
              </Badge>
            ) : null}
          </div>
          <p className="text-sm text-muted-foreground">集中管理 iOS 与 Android 测试分发项目、版本归档与安装入口。</p>
        </div>
        <div className="flex flex-wrap items-center gap-2">
          <Button variant="outline" onClick={() => setDialog({ kind: 'create' })}>
            <Plus />新建项目
          </Button>
          <Button onClick={() => setDialog({ kind: 'quick-upload' })}>
            <Upload />上传安装包
          </Button>
        </div>
      </div>

      {missing ? <ErrorAlert message="没有找到该项目，可能已被删除。" /> : null}

      {projects.length > 0 ? (
        <section aria-label="运行概览" className="grid gap-3 sm:grid-cols-2 lg:grid-cols-4">
          <StatCard
            icon={<Layers className="size-4 text-muted-foreground" />}
            label="注册项目"
            value={String(overview?.project_count ?? projects.length)}
            hint={`iOS ${platformCounts.ios} · Android ${platformCounts.android}`}
          />
          <StatCard
            icon={<Boxes className="size-4 text-muted-foreground" />}
            label="已发布构建"
            value={String(overview?.ready_build_count ?? 0)}
            hint={overview?.pending_build_count ? `另有 ${overview.pending_build_count} 个待确认上传` : '全部构建状态正常'}
          />
          <StatCard
            icon={<Download className="size-4 text-muted-foreground" />}
            label="累计安装下载"
            value={String(overview?.total_downloads ?? 0)}
            hint="所有项目已授权下载总计"
          />
          <StatCard
            icon={<HardDrive className="size-4 text-muted-foreground" />}
            label="制品存储占用"
            value={fileSize(overview?.total_file_size ?? 0)}
            hint="本地磁盘有效构建包体总大小"
          />
        </section>
      ) : null}

      {recentBuilds.length > 0 ? (
        <section aria-label="最近发布" className="space-y-3">
          <div className="flex items-center justify-between gap-2">
            <h2 className="flex items-center gap-2 text-sm font-semibold tracking-tight text-foreground">
              <Clock3 className="size-4 text-muted-foreground" />
              最近发布
            </h2>
            <span className="text-xs text-muted-foreground">最新 {Math.min(recentBuilds.length, 4)} 条构建</span>
          </div>
          <div className="grid gap-2.5 sm:grid-cols-2 lg:grid-cols-4">
            {recentBuilds.slice(0, 4).map(item => {
              const build = item.build
              const id = build?.upload_id
              if (!id) return null
              const proj = projects.find(p => p.id === item.project_id)
              return (
                <div
                  key={id}
                  className="group flex items-center gap-3 rounded-xl border bg-card p-3 transition-colors hover:border-foreground/20"
                >
                  <AppIcon iconUrl={build.icon_url} platform={build.platform} alt={item.project_name ?? ''} size="sm" />
                  <div className="min-w-0 flex-1">
                    <div className="flex items-center gap-1.5">
                      <a
                        href={`#projects/${item.project_id}`}
                        className="truncate text-sm font-medium hover:underline"
                      >
                        {item.project_name}
                      </a>
                      <span className="shrink-0 font-mono text-[11px] text-muted-foreground">
                        {formatVersion(build.bundle_version, build.build_number)}
                      </span>
                    </div>
                    <p className="truncate text-xs text-muted-foreground tabular-nums">
                      {platformName(build.platform)} · {fileSize(build.file_size ?? 0)} · {formatRelative(build.created_at?.seconds)}
                    </p>
                  </div>
                  {item.install_url ? (
                    <Button
                      variant="ghost"
                      size="icon-sm"
                      type="button"
                      className="shrink-0 text-muted-foreground hover:text-foreground"
                      aria-label={`分享 ${item.project_name} ${formatVersion(build.bundle_version, build.build_number)}`}
                      onClick={() => setDialog({
                        kind: 'share',
                        title: `分享 ${item.project_name}`,
                        subtitle: `${formatVersion(build.bundle_version, build.build_number)} · ${platformName(build.platform)}`,
                        buildUrl: item.install_url,
                        projectUrl: proj?.project_url,
                        defaultMode: 'build',
                        passwordProtected: proj?.password_protected,
                      })}
                    >
                      <QrCode className="size-4" />
                    </Button>
                  ) : null}
                </div>
              )
            })}
          </div>
        </section>
      ) : null}

      {projects.length ? (
        <section aria-label="项目列表" className="space-y-4">
          <div className="flex flex-wrap items-center justify-between gap-3">
            <div className="flex min-w-0 flex-1 flex-wrap items-center gap-2">
              <InputGroup className="min-w-52 flex-1 bg-background sm:max-w-xs">
                <InputGroupAddon><Search /></InputGroupAddon>
                <InputGroupInput
                  aria-label="搜索项目"
                  placeholder="搜索名称、包 ID 或短链…"
                  type="search"
                  value={query}
                  onChange={event => onFilters({ ...filters, query: event.target.value })}
                />
              </InputGroup>
              <Select
                value={platform || 'all'}
                onValueChange={value => onFilters({ ...filters, platform: value === 'ios' || value === 'android' ? value : '' })}
              >
                <SelectTrigger aria-label="按平台筛选" className="w-30 shrink-0 bg-background"><SelectValue /></SelectTrigger>
                <SelectContent>
                  <SelectItem value="all">全部平台</SelectItem>
                  <SelectItem value="ios">iOS</SelectItem>
                  <SelectItem value="android">Android</SelectItem>
                </SelectContent>
              </Select>
              <Select
                value={sort}
                onValueChange={value => onFilters({ ...filters, sort: value as ProjectSort })}
              >
                <SelectTrigger aria-label="排序方式" className="w-32 shrink-0 bg-background"><SelectValue /></SelectTrigger>
                <SelectContent>
                  <SelectItem value="updated">最近更新</SelectItem>
                  <SelectItem value="name">按名称</SelectItem>
                  <SelectItem value="builds">按构建数</SelectItem>
                  <SelectItem value="downloads">按下载量</SelectItem>
                </SelectContent>
              </Select>
            </div>
            {search || platform ? (
              <p className="text-sm text-muted-foreground tabular-nums" role="status">
                匹配 {visible.length} / {projects.length} 个项目
              </p>
            ) : null}
          </div>

          {visible.length ? (
            <ul className="grid gap-4 sm:grid-cols-2 lg:grid-cols-3">
              {visible.map(project => {
                const latest = project.latest_build
                return (
                  <li className="min-w-0" key={project.id}>
                    <Card className="flex h-full flex-col gap-0 overflow-hidden pb-0 transition-all hover:border-foreground/20 hover:shadow-sm">
                      <CardHeader className="gap-3 pb-3">
                        <div className="flex min-w-0 items-start gap-3">
                          <AppIcon iconUrl={latest?.icon_url} platform={project.platform} alt={project.name ?? ''} />
                          <div className="min-w-0 flex-1 space-y-1">
                            <div className="flex items-start justify-between gap-2">
                              <h2 className="truncate text-base font-semibold tracking-tight">
                                <a className="rounded-sm hover:underline" href={`#projects/${project.id}`}>
                                  {project.name}
                                </a>
                              </h2>
                              <AccessBadge protectedDownload={project.password_protected} />
                            </div>
                            <p className="truncate font-mono text-xs text-muted-foreground">
                              {platformName(project.platform)} · {project.bundle_id}
                            </p>
                          </div>
                        </div>
                        {project.description ? (
                          <p className="line-clamp-2 text-xs leading-5 text-muted-foreground">{project.description}</p>
                        ) : null}
                      </CardHeader>

                      <CardContent className="flex flex-1 flex-col gap-3 pb-4">
                        <div className="rounded-lg border bg-muted/35 px-3 py-2.5 text-xs">
                          {latest ? (
                            <div className="flex items-center justify-between gap-2">
                              <div className="min-w-0">
                                <p className="truncate font-medium text-foreground tabular-nums">
                                  最新 {formatVersion(latest.bundle_version, latest.build_number)}
                                </p>
                                <p className="mt-0.5 truncate text-muted-foreground tabular-nums">
                                  {fileSize(latest.file_size ?? 0)} · {formatRelative(latest.created_at?.seconds)}
                                </p>
                              </div>
                              {project.slug ? (
                                <code className="shrink-0 rounded bg-background px-1.5 py-0.5 font-mono text-[11px] text-muted-foreground ring-1 ring-border">
                                  /p/{project.slug}
                                </code>
                              ) : null}
                            </div>
                          ) : (
                            <div className="flex items-center justify-between gap-2 text-muted-foreground">
                              <span>暂无已发布构建</span>
                              {project.slug ? (
                                <code className="rounded bg-background px-1.5 py-0.5 font-mono text-[11px] ring-1 ring-border">
                                  /p/{project.slug}
                                </code>
                              ) : null}
                            </div>
                          )}
                        </div>

                        <div className="mt-auto flex items-center gap-4 text-xs text-muted-foreground tabular-nums">
                          <span><strong className="font-medium text-foreground">{project.build_count ?? 0}</strong> 构建</span>
                          <span><strong className="font-medium text-foreground">{project.total_downloads ?? 0}</strong> 下载</span>
                          <span>{fileSize(project.total_file_size ?? 0)}</span>
                        </div>
                      </CardContent>

                      <CardFooter className="mt-auto flex items-center justify-between gap-2 border-t bg-muted/25 px-3 py-2.5 sm:px-4">
                        <Button asChild variant="ghost" size="sm">
                          <a href={`#projects/${project.id}`} aria-label={`查看 ${project.name} 详情`}>
                            进入项目<ArrowUpRight className="size-3.5 text-muted-foreground" />
                          </a>
                        </Button>
                        <div className="flex items-center gap-1.5">
                          {project.project_url ? (
                            <Button
                              variant="ghost"
                              size="icon-sm"
                              type="button"
                              title="分享固定链接与二维码"
                              aria-label={`分享 ${project.name} 安装链接`}
                              onClick={() => setDialog({
                                kind: 'share',
                                title: `分享 ${project.name}`,
                                subtitle: `${platformName(project.platform)} · ${project.bundle_id}`,
                                projectUrl: project.project_url,
                                buildUrl: project.latest_install_url,
                                defaultMode: 'project',
                                passwordProtected: project.password_protected,
                              })}
                            >
                              <QrCode className="size-4" />
                            </Button>
                          ) : null}
                          <Button
                            variant="outline"
                            size="sm"
                            type="button"
                            aria-label={`上传构建到 ${project.name}`}
                            onClick={() => setDialog({ kind: 'upload', project })}
                          >
                            <Upload className="size-3.5" />上传
                          </Button>
                        </div>
                      </CardFooter>
                    </Card>
                  </li>
                )
              })}
            </ul>
          ) : (
            <Card>
              <Empty>
                <EmptyHeader>
                  <EmptyMedia variant="icon"><SearchX /></EmptyMedia>
                  <EmptyTitle>没有匹配的项目</EmptyTitle>
                  <EmptyDescription>试试其他关键词或重置筛选条件。</EmptyDescription>
                </EmptyHeader>
                <EmptyContent>
                  <Button variant="outline" onClick={() => onFilters({ query: '', platform: '', sort })}>清除筛选</Button>
                </EmptyContent>
              </Empty>
            </Card>
          )}
        </section>
      ) : (
        <Card className="overflow-hidden">
          <CardContent className="p-6 sm:p-10">
            <Label
              className={cn(
                'relative grid min-h-56 cursor-pointer place-items-center content-center gap-3 rounded-2xl border-2 border-dashed bg-muted/25 px-6 py-10 text-center transition-colors hover:border-foreground/40 focus-within:ring-2 focus-within:ring-ring/50',
                heroDragging && 'border-foreground bg-accent',
              )}
              onDragOver={event => { event.preventDefault(); setHeroDragging(true) }}
              onDragLeave={() => setHeroDragging(false)}
              onDrop={event => {
                event.preventDefault()
                event.stopPropagation()
                dragDepthRef.current = 0
                setPageDragging(false)
                setHeroDragging(false)
                const files = event.dataTransfer.files
                if (!files || files.length === 0) return
                if (files.length > 1) {
                  notify('仅支持单文件极速上传，请一次拖入一个 .ipa 或 .apk 文件。', 'error')
                  return
                }
                const err = validatePackageFile(files[0])
                if (err) {
                  notify(err, 'error')
                  return
                }
                setDialog({ kind: 'quick-upload', file: files[0] })
              }}
            >
              <Input
                type="file"
                className="absolute inset-0 h-full cursor-pointer opacity-0"
                aria-label="拖入或选择安装包快速发布"
                accept=".ipa,.apk"
                onChange={event => {
                  const files = event.target.files
                  if (files && files.length === 1) {
                    const err = validatePackageFile(files[0])
                    if (err) {
                      notify(err, 'error')
                    } else {
                      setDialog({ kind: 'quick-upload', file: files[0] })
                    }
                  }
                  event.target.value = ''
                }}
              />
              <span className="grid size-12 place-items-center rounded-2xl border bg-background shadow-xs" aria-hidden="true">
                <Upload className="size-5" />
              </span>
              <div className="space-y-1">
                <p className="text-base font-semibold tracking-tight">拖入或点击上传你的第一个安装包</p>
                <p className="mx-auto max-w-md text-sm font-normal text-muted-foreground">
                  支持 .ipa 与 .apk 文件，上传后自动解析包名、版本与图标并引导一键创建项目与分享二维码。
                </p>
              </div>
            </Label>
            <div className="mt-5 flex justify-center">
              <Button variant="ghost" size="sm" type="button" onClick={() => setDialog({ kind: 'create' })}>
                <Plus className="size-3.5" />或手动新建空项目（用于先签发 CLI 上传令牌）
              </Button>
            </div>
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
              <p className="text-lg font-semibold tracking-tight">松开鼠标，立即上传并解析安装包</p>
              <p className="text-sm text-muted-foreground">支持单个 .ipa 或 .apk 文件，自动匹配已有项目或引导新建项目</p>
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
            notify(`已创建项目「${created.name}」`)
            onCreated(created)
          }}
        />
      ) : null}

      {dialog?.kind === 'quick-upload' ? (
        <QuickUploadDialog
          client={client}
          initialFile={dialog.file}
          close={() => setDialog(undefined)}
          onPublished={() => onRefresh()}
        />
      ) : null}

      {dialog?.kind === 'upload' ? (
        <UploadDialog
          client={client}
          projects={projects}
          initialProject={dialog.project}
          close={() => setDialog(undefined)}
          onUploaded={() => onRefresh()}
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

function StatCard({ icon, label, value, hint }: { icon: React.ReactNode; label: string; value: string; hint: string }) {
  return (
    <Card className="gap-2 py-4">
      <CardContent className="space-y-1.5 px-4">
        <div className="flex items-center justify-between text-xs text-muted-foreground">
          <span>{label}</span>
          {icon}
        </div>
        <p className="text-2xl font-semibold tracking-tight tabular-nums">{value}</p>
        <p className="truncate text-xs text-muted-foreground">{hint}</p>
      </CardContent>
    </Card>
  )
}

function NewProject({ client, close, onCreated }: { client: Api<never>; close: () => void; onCreated: (project: Project) => void }) {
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
      if (!created?.id) throw new Error('服务器未返回已创建的项目。')
      onCreated({ ...created, id: created.id })
    } catch (err) {
      setError(errorMessage(err))
    } finally {
      setBusy(false)
    }
  }

  return (
    <Modal title="新建项目" description="为同一平台和包 ID 的应用管理构建版本与固定分发入口。" close={close} busy={busy}>
      <form className="grid gap-4" onSubmit={create}>
        <div className="grid gap-4 sm:grid-cols-2">
          <div className="grid gap-2">
            <Label htmlFor="project-name">项目名称</Label>
            <Input id="project-name" name="name" placeholder="例如 Demo App" maxLength={100} required autoFocus />
          </div>
          <div className="grid gap-2">
            <Label htmlFor="project-platform">平台</Label>
            <Select value={platform} onValueChange={setPlatform} required>
              <SelectTrigger id="project-platform" className="w-full"><SelectValue placeholder="选择平台" /></SelectTrigger>
              <SelectContent>
                <SelectItem value="ios">iOS (.ipa)</SelectItem>
                <SelectItem value="android">Android (.apk)</SelectItem>
              </SelectContent>
            </Select>
          </div>
        </div>
        <div className="grid gap-2">
          <Label htmlFor="project-bundle">包 ID</Label>
          <Input id="project-bundle" name="bundle" placeholder="com.example.app" pattern="[A-Za-z0-9._\-]+" maxLength={256} required className="font-mono" />
        </div>
        <div className="grid gap-2">
          <Label htmlFor="project-description">项目简介 <span className="font-normal text-muted-foreground">（可选）</span></Label>
          <Textarea id="project-description" name="description" rows={2} maxLength={500} placeholder="例如：测试环境内部每日构建" />
        </div>
        <div className="grid gap-4 sm:grid-cols-2">
          <div className="grid gap-2">
            <Label htmlFor="project-slug">自定义短链 <span className="font-normal text-muted-foreground">（可选）</span></Label>
            <Input
              id="project-slug"
              name="slug"
              value={slug}
              onChange={event => setSlug(event.target.value.toLowerCase())}
              placeholder="留空自动生成"
              pattern="[a-z0-9]([a-z0-9\-]{0,62}[a-z0-9])?"
              maxLength={64}
              className="font-mono text-xs"
            />
            <p className="font-mono text-[11px] text-muted-foreground">/p/{slug || 'auto-slug'}</p>
          </div>
          <div className="grid gap-2">
            <Label htmlFor="project-max-builds">保留版本上限 <span className="font-normal text-muted-foreground">（0 不限制）</span></Label>
            <Input id="project-max-builds" name="max_builds" type="number" min={0} max={1000} defaultValue={0} />
          </div>
        </div>
        <div className="grid gap-2">
          <Label htmlFor="project-access">下载权限</Label>
          <Select value={protectedDownload ? 'protected' : 'public'} onValueChange={value => setProtectedDownload(value === 'protected')}>
            <SelectTrigger id="project-access" className="w-full"><SelectValue /></SelectTrigger>
            <SelectContent>
              <SelectItem value="public">公开下载（持有链接即可安装）</SelectItem>
              <SelectItem value="protected">密码保护（下载前需验证密码）</SelectItem>
            </SelectContent>
          </Select>
        </div>
        {protectedDownload ? (
          <div className="grid gap-2">
            <Label htmlFor="initial-password">下载密码</Label>
            <Input id="initial-password" name="password" type="password" autoComplete="new-password" minLength={8} maxLength={128} required placeholder="8 到 128 位字符" />
          </div>
        ) : null}
        {error ? <ErrorAlert message={error} /> : null}
        <DialogFooter>
          <Button variant="outline" type="button" disabled={busy} onClick={close}>取消</Button>
          <Button type="submit" disabled={!platform || busy}>{busy ? '正在创建…' : '创建项目'}</Button>
        </DialogFooter>
      </form>
    </Modal>
  )
}
