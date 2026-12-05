import { useEffect, useMemo, useState } from 'react'
import type { FormEvent } from 'react'
import {
  ArrowUpRight, CheckCircle2, Clock3, Download, FileText, History, KeyRound,
  Link2, Loader2, Plus, QrCode, Search, Send, Settings2, Terminal, Trash2, Upload, Webhook,
} from 'lucide-react'
import { Badge } from '@/components/ui/badge'
import { Breadcrumb, BreadcrumbItem, BreadcrumbLink, BreadcrumbList, BreadcrumbPage, BreadcrumbSeparator } from '@/components/ui/breadcrumb'
import { Button } from '@/components/ui/button'
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from '@/components/ui/card'
import { DialogFooter } from '@/components/ui/dialog'
import { Empty, EmptyDescription, EmptyHeader, EmptyMedia, EmptyTitle } from '@/components/ui/empty'
import { Input } from '@/components/ui/input'
import { InputGroup, InputGroupAddon, InputGroupInput } from '@/components/ui/input-group'
import { Label } from '@/components/ui/label'
import { RadioGroup, RadioGroupItem } from '@/components/ui/radio-group'
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/components/ui/select'
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from '@/components/ui/table'
import { Tabs, TabsContent, TabsList, TabsTrigger } from '@/components/ui/tabs'
import { Textarea } from '@/components/ui/textarea'
import { Distributionv1BuildStatus } from './api/swagger/Api'
import type {
  Api, Distributionv1GetBuildResponse, Distributionv1TestProjectWebhookResponse, Distributionv1Token,
} from './api/swagger/Api'
import {
  errorMessage, fileSize, formatDate, formatRelative, formatVersion,
  pageSize, platformName, platforms, projectTabs, uploadSourceLabel,
} from './console'
import type { Project, ProjectTab } from './console'
import { useToast } from './toast-context'
import {
  AccessBadge, AppIcon, CodeBlock, ConfirmAction, CopyField, ErrorAlert,
  LoadingState, Modal, Pagination, QRCodeBox, ShareModal,
} from './ui'
import UploadDialog from './UploadDialog'

type ProjectProps = {
  project: Project
  client: Api<never>
  publicBaseUrl?: string
  onRefreshProjects: () => void
}

interface DetailProps extends ProjectProps {
  tab: ProjectTab
  onChanged: (project: Project) => void
  onDeleted: () => void
}

export default function ProjectDetail({
  project,
  client,
  publicBaseUrl,
  tab,
  onChanged,
  onDeleted,
  onRefreshProjects,
}: DetailProps) {
  const [buildRevision, reloadBuilds] = useState(0)
  const [uploading, setUploading] = useState(false)
  const [sharingProject, setSharingProject] = useState(false)
  const target = `#projects/${project.id}`

  return (
    <div className="space-y-5">
      <Breadcrumb aria-label="面包屑">
        <BreadcrumbList>
          <BreadcrumbItem><BreadcrumbLink href="#projects">工作台</BreadcrumbLink></BreadcrumbItem>
          <BreadcrumbSeparator />
          <BreadcrumbItem><BreadcrumbPage>{project.name}</BreadcrumbPage></BreadcrumbItem>
        </BreadcrumbList>
      </Breadcrumb>

      <div className="flex flex-wrap items-start justify-between gap-4">
        <div className="flex min-w-0 items-start gap-3.5">
          <AppIcon iconUrl={project.latest_build?.icon_url} platform={project.platform} alt={project.name ?? ''} size="lg" />
          <div className="min-w-0 space-y-1.5">
            <div className="flex flex-wrap items-center gap-2">
              <h1 className="text-2xl leading-tight font-semibold tracking-tight wrap-anywhere sm:text-3xl">{project.name}</h1>
              <AccessBadge protectedDownload={project.password_protected} />
            </div>
            <div className="flex flex-wrap items-center gap-x-2.5 gap-y-1 text-xs text-muted-foreground sm:text-sm">
              <span>{platformName(project.platform)}</span>
              <span aria-hidden="true">·</span>
              <code className="font-mono text-xs wrap-anywhere">{project.bundle_id}</code>
              {project.slug ? (
                <>
                  <span aria-hidden="true">·</span>
                  <button
                    type="button"
                    className="inline-flex items-center gap-1 rounded-md border bg-background px-2 py-0.5 font-mono text-xs text-foreground transition-colors hover:bg-muted"
                    onClick={() => setSharingProject(true)}
                  >
                    <Link2 className="size-3 text-muted-foreground" />
                    /p/{project.slug}
                  </button>
                </>
              ) : null}
            </div>
            {project.description ? (
              <p className="max-w-2xl text-sm text-muted-foreground">{project.description}</p>
            ) : null}
          </div>
        </div>
        <div className="flex flex-wrap items-center gap-2">
          {project.project_url ? (
            <Button variant="outline" type="button" onClick={() => setSharingProject(true)}>
              <QrCode />分享入口
            </Button>
          ) : null}
          <Button onClick={() => setUploading(true)}><Upload />上传构建</Button>
        </div>
      </div>

      <div className="flex flex-wrap items-center gap-x-5 gap-y-1.5 rounded-xl border bg-card px-4 py-2.5 text-xs text-muted-foreground tabular-nums">
        <span>已发布构建 <strong className="font-semibold text-foreground">{project.build_count ?? 0}</strong></span>
        <span>累计下载 <strong className="font-semibold text-foreground">{project.total_downloads ?? 0}</strong></span>
        <span>占用空间 <strong className="font-semibold text-foreground">{fileSize(project.total_file_size ?? 0)}</strong></span>
        <span>
          保留上限{' '}
          <strong className="font-semibold text-foreground">
            {project.max_builds ? `最近 ${project.max_builds} 个` : '不限制'}
          </strong>
        </span>
        {project.latest_build ? (
          <span>
            最新版本{' '}
            <strong className="font-semibold text-foreground">
              {formatVersion(project.latest_build.bundle_version, project.latest_build.build_number)}
            </strong>
          </span>
        ) : null}
      </div>

      <Tabs
        value={tab}
        onValueChange={value => {
          const next = projectTabs.find(item => item.id === value)
          if (next) window.location.hash = target + next.path
        }}
        activationMode="manual"
        className="gap-4"
      >
        <TabsList aria-label="项目详情" className="w-fit">
          {projectTabs.map(item => <TabsTrigger key={item.id} value={item.id}>{item.label}</TabsTrigger>)}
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
          <Tokens
            project={project}
            client={client}
            publicBaseUrl={publicBaseUrl}
            onRefreshProjects={onRefreshProjects}
          />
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
          title={`分享 ${project.name}`}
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

function Builds({
  project,
  client,
  revision,
  onRefreshProjects,
}: Omit<ProjectProps, 'publicBaseUrl'> & { revision: number }) {
  const [builds, setBuilds] = useState<Distributionv1GetBuildResponse[]>()
  const [page, setPage] = useState(0)
  const [pages, setPages] = useState(0)
  const [total, setTotal] = useState(0)
  const [searchInput, setSearchInput] = useState('')
  const [query, setQuery] = useState('')
  const [status, setStatus] = useState<'all' | 'ready' | 'pending'>('all')
  const [selected, setSelected] = useState<string[]>([])
  const [changes, reload] = useState(0)
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState('')
  const [sharing, setSharing] = useState<Distributionv1GetBuildResponse>()
  const [inspecting, setInspecting] = useState<Distributionv1GetBuildResponse>()
  const { notify } = useToast()

  useEffect(() => {
    const timer = window.setTimeout(() => {
      setPage(0)
      setQuery(searchInput.trim())
    }, 220)
    return () => window.clearTimeout(timer)
  }, [searchInput])

  useEffect(() => {
    const controller = new AbortController()
    client.v1.projectsBuildsList(
      project.id,
      { page, page_size: pageSize, query: query || undefined, status },
      { signal: controller.signal },
    ).then(({ data }) => {
      setBuilds(data.data?.builds || [])
      setPages(data.data?.total_page || 0)
      setTotal(data.data?.total_size ?? 0)
      setSelected([])
    }).catch((err: unknown) => {
      if (!controller.signal.aborted) setError(errorMessage(err))
    })
    return () => controller.abort()
  }, [client, project.id, page, query, status, revision, changes])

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
      notify('构建已删除')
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
      notify(`已批量删除 ${count} 个构建`)
    } catch (err) {
      setError(errorMessage(err))
    } finally {
      setBusy(false)
    }
  }

  return (
    <Card className="gap-0 pb-0">
      <CardHeader className="gap-3 pb-4">
        <div className="flex flex-wrap items-center justify-between gap-3">
          <div className="flex items-center gap-2">
            <CardTitle role="heading" aria-level={2}>构建记录</CardTitle>
            {total > 0 ? <Badge variant="secondary" className="tabular-nums">{total}</Badge> : null}
          </div>
          <div className="flex flex-wrap items-center gap-2">
            <InputGroup className="w-56 bg-background sm:w-64">
              <InputGroupAddon><Search /></InputGroupAddon>
              <InputGroupInput
                aria-label="筛选构建"
                placeholder="搜索版本号、构建号或日志…"
                type="search"
                value={searchInput}
                onChange={event => setSearchInput(event.target.value)}
              />
            </InputGroup>
            <Select
              value={status}
              onValueChange={val => {
                setPage(0)
                setStatus(val === 'ready' || val === 'pending' ? val : 'all')
              }}
            >
              <SelectTrigger aria-label="按状态筛选" className="w-28 bg-background"><SelectValue /></SelectTrigger>
              <SelectContent>
                <SelectItem value="all">全部状态</SelectItem>
                <SelectItem value="ready">已发布</SelectItem>
                <SelectItem value="pending">待确认</SelectItem>
              </SelectContent>
            </Select>
          </div>
        </div>

        {selected.length > 0 ? (
          <div className="flex flex-wrap items-center justify-between gap-2 rounded-lg border bg-muted/45 px-3 py-2 text-sm">
            <span className="font-medium tabular-nums">已选择 {selected.length} 项</span>
            <div className="flex items-center gap-2">
              <Button type="button" variant="ghost" size="sm" onClick={() => setSelected([])}>取消选择</Button>
              <ConfirmAction
                label="批量删除"
                variant="destructive"
                title={`删除选中的 ${selected.length} 个构建？`}
                description="这些版本的安装包与安装链接会立即失效，且无法恢复。"
                disabled={busy}
                onConfirm={removeBatch}
              />
            </div>
          </div>
        ) : null}
      </CardHeader>

      {error ? <CardContent className="pb-4"><ErrorAlert message={error} /></CardContent> : null}
      {!builds && !error ? <LoadingState label="正在加载构建…" /> : null}
      {builds?.length === 0 ? (
        <Empty className="rounded-none border-t">
          <EmptyHeader>
            <EmptyMedia variant="icon"><History /></EmptyMedia>
            <EmptyTitle>{query || status !== 'all' ? '没有匹配的构建' : '暂无构建'}</EmptyTitle>
            <EmptyDescription>
              {query || status !== 'all'
                ? '尝试更换关键词或切换状态筛选。'
                : '上传构建后，可以在这里查看版本、编辑更新日志并扫码分享安装链接。'}
            </EmptyDescription>
          </EmptyHeader>
        </Empty>
      ) : null}

      {builds?.length ? (
        <div tabIndex={0} role="region" aria-label="构建版本列表" className="overflow-x-auto">
          <Table>
            <TableHeader className="border-t bg-muted/45">
              <TableRow>
                <TableHead className="w-10 pl-4 sm:pl-6">
                  <input
                    type="checkbox"
                    aria-label="全选当前页"
                    checked={allSelected}
                    onChange={toggleAll}
                    className="size-4 rounded border-input accent-primary"
                  />
                </TableHead>
                <TableHead>版本 / 日志</TableHead>
                <TableHead>状态</TableHead>
                <TableHead className="hidden lg:table-cell">来源</TableHead>
                <TableHead className="hidden sm:table-cell">下载</TableHead>
                <TableHead className="hidden md:table-cell">大小</TableHead>
                <TableHead className="hidden md:table-cell">发布时间</TableHead>
                <TableHead className="pr-4 text-right sm:pr-6">操作</TableHead>
              </TableRow>
            </TableHeader>
            <TableBody>
              {builds.map(entry => {
                const build = entry.build
                const id = build?.upload_id
                if (!id) return null
                const ready = build.status === Distributionv1BuildStatus.BuildStatusBUILDSTATUSREADY
                const checked = selected.includes(id)
                return (
                  <TableRow key={id} data-state={checked ? 'selected' : undefined}>
                    <TableCell className="pl-4 sm:pl-6">
                      <input
                        type="checkbox"
                        aria-label={`选择 ${formatVersion(build.bundle_version, build.build_number)}`}
                        checked={checked}
                        onChange={() => toggleOne(id)}
                        className="size-4 rounded border-input accent-primary"
                      />
                    </TableCell>
                    <TableCell className="min-w-44 py-3 whitespace-normal">
                      <div className="flex items-start gap-2.5">
                        <AppIcon iconUrl={build.icon_url} platform={build.platform} alt={build.app_title ?? ''} size="sm" />
                        <div className="min-w-0">
                          <button
                            type="button"
                            className="text-left font-medium hover:underline wrap-anywhere"
                            onClick={() => setInspecting(entry)}
                          >
                            {ready ? formatVersion(build.bundle_version, build.build_number) : '待确认构建'}
                          </button>
                          <p className="truncate text-xs text-muted-foreground">
                            {build.app_title || id}
                          </p>
                          {build.release_notes ? (
                            <p className="mt-0.5 line-clamp-1 max-w-sm text-xs text-muted-foreground/90">
                              {build.release_notes}
                            </p>
                          ) : null}
                        </div>
                      </div>
                    </TableCell>
                    <TableCell>
                      <Badge variant={ready ? 'secondary' : 'outline'} className="gap-1">
                        {ready ? <CheckCircle2 className="size-3 text-emerald-600 dark:text-emerald-400" /> : <Clock3 className="size-3" />}
                        {ready ? '已发布' : '待确认'}
                      </Badge>
                    </TableCell>
                    <TableCell className="hidden text-xs text-muted-foreground lg:table-cell">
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
                    <TableCell className="hidden text-muted-foreground tabular-nums md:table-cell" title={formatDate(build.created_at?.seconds)}>
                      {formatRelative(build.created_at?.seconds)}
                    </TableCell>
                    <TableCell className="pr-2 text-right sm:pr-4">
                      <div className="flex justify-end gap-0.5">
                        <Button variant="ghost" size="sm" type="button" onClick={() => setInspecting(entry)}>
                          <FileText className="hidden sm:block" />详情
                        </Button>
                        {entry.install_url ? (
                          <Button variant="ghost" size="sm" type="button" onClick={() => setSharing(entry)}>
                            <QrCode className="hidden sm:block" />分享
                          </Button>
                        ) : null}
                        <ConfirmAction
                          label="删除"
                          title="删除此构建？"
                          description="该版本的安装链接与安装包会立即失效。"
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

      <Pagination page={page} pages={pages} total={total} setPage={setPage} />

      {sharing?.install_url ? (
        <ShareModal
          title="分享安装链接"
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
            setBuilds(prev => prev?.map(item =>
              item.build?.upload_id === updated.build?.upload_id ? updated : item,
            ))
            onRefreshProjects()
          }}
        />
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
  const build = entry.build
  const uploadId = build?.upload_id ?? ''
  const [notes, setNotes] = useState(build?.release_notes ?? '')
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState('')
  const [savedNotice, setSavedNotice] = useState(false)

  async function saveNotes(event: FormEvent<HTMLFormElement>) {
    event.preventDefault()
    if (!uploadId) return
    setBusy(true)
    setError('')
    setSavedNotice(false)
    try {
      const { data } = await client.v1.buildsPartialUpdate(uploadId, { release_notes: notes })
      if (!data.data?.build) throw new Error('服务器未返回更新后的构建。')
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
            <dt className="text-muted-foreground">上传标识 (Upload ID)</dt>
            <dd className="mt-0.5 font-mono break-all text-foreground">{uploadId}</dd>
          </div>
          <div>
            <dt className="text-muted-foreground">文件大小</dt>
            <dd className="mt-0.5 font-medium text-foreground tabular-nums">{build?.file_size ? fileSize(build.file_size) : '—'}</dd>
          </div>
          <div>
            <dt className="text-muted-foreground">上传来源</dt>
            <dd className="mt-0.5 font-medium text-foreground">{uploadSourceLabel(build?.upload_source)}</dd>
          </div>
          <div>
            <dt className="text-muted-foreground">下载次数</dt>
            <dd className="mt-0.5 font-medium text-foreground tabular-nums">{build?.download_count ?? 0}</dd>
          </div>
          <div>
            <dt className="text-muted-foreground">创建时间</dt>
            <dd className="mt-0.5 text-foreground tabular-nums">{formatDate(build?.created_at?.seconds)}</dd>
          </div>
          <div>
            <dt className="text-muted-foreground">发布完成</dt>
            <dd className="mt-0.5 text-foreground tabular-nums">{formatDate(build?.ready_at?.seconds)}</dd>
          </div>
        </dl>

        {entry.install_url ? (
          <div className="flex flex-col items-center gap-4 rounded-xl border bg-muted/25 p-4 sm:flex-row">
            <QRCodeBox value={entry.install_url} size={112} />
            <div className="min-w-0 flex-1 space-y-2.5">
              <p className="text-xs font-medium text-muted-foreground">单版本安装链接</p>
              <CopyField label="安装链接" value={entry.install_url} />
              <Button asChild variant="outline" size="sm">
                <a href={entry.install_url} target="_blank" rel="noreferrer">打开安装页<ArrowUpRight /></a>
              </Button>
            </div>
          </div>
        ) : null}

        <form className="grid gap-3" onSubmit={saveNotes}>
          <div className="grid gap-2">
            <Label htmlFor="detail-release-notes">更新日志</Label>
            <Textarea
              id="detail-release-notes"
              rows={4}
              maxLength={4000}
              value={notes}
              onChange={event => { setNotes(event.target.value); setSavedNotice(false) }}
              placeholder="补充本次构建的变更说明，将同步展示在公开安装页上…"
            />
          </div>
          {error ? <ErrorAlert message={error} /> : null}
          {savedNotice ? (
            <p className="flex items-center gap-1.5 text-xs text-emerald-700 dark:text-emerald-400" role="status">
              <CheckCircle2 className="size-3.5" />更新日志已保存。
            </p>
          ) : null}
          <DialogFooter>
            <Button type="button" variant="outline" onClick={close} disabled={busy}>关闭</Button>
            <Button type="submit" disabled={busy || notes === (build?.release_notes ?? '')}>
              {busy ? '正在保存…' : '保存日志'}
            </Button>
          </DialogFooter>
        </form>
      </div>
    </Modal>
  )
}

function Tokens({ project, client, publicBaseUrl }: ProjectProps) {
  const [tokens, setTokens] = useState<Distributionv1Token[]>()
  const [page, setPage] = useState(0)
  const [pages, setPages] = useState(0)
  const [total, setTotal] = useState(0)
  const [revision, reload] = useState(0)
  const [issuing, setIssuing] = useState(false)
  const [secret, setSecret] = useState('')
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState('')
  const { notify } = useToast()

  const serverUrl = publicBaseUrl || window.location.origin
  const ext = project.platform === platforms.ios ? 'App.ipa' : 'App.apk'

  useEffect(() => {
    const controller = new AbortController()
    client.v1.projectsTokensList(project.id, { page, page_size: pageSize }, { signal: controller.signal }).then(({ data }) => {
      setTokens(data.data?.tokens || [])
      setPages(data.data?.total_page || 0)
      setTotal(data.data?.total_size ?? 0)
    }).catch((err: unknown) => {
      if (!controller.signal.aborted) setError(errorMessage(err))
    })
    return () => controller.abort()
  }, [client, project.id, page, revision])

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
      if (!data.data?.secret) throw new Error('服务器未返回上传令牌。')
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
      notify('上传令牌已吊销')
    } catch (err) {
      setError(errorMessage(err))
    } finally {
      setBusy(false)
    }
  }

  const cliSnippet = (tokenValue: string) =>
    `APDS_SERVER="${serverUrl}" \\\nAPDS_TOKEN="${tokenValue}" \\\napds upload --notes "Release build" ./path/to/${ext}`

  const ghActionsSnippet = `- name: Upload build to APDS\n  env:\n    APDS_SERVER: ${serverUrl}\n    APDS_TOKEN: \${{ secrets.APDS_TOKEN }}\n  run: apds upload --notes "\${{ github.event.head_commit.message }}" ./dist/${ext}`

  return (
    <div className="space-y-4">
      <Card className="gap-0 pb-0">
        <CardHeader className="flex flex-wrap items-start justify-between gap-3 pb-4">
          <div className="space-y-1">
            <CardTitle role="heading" aria-level={2}>CLI 上传令牌</CardTitle>
            <CardDescription>每个令牌仅限向当前项目上传与确认构建，适合配置在本地脚本或 CI/CD 流水线中。</CardDescription>
          </div>
          <Button variant="outline" disabled={busy} onClick={() => { setError(''); setIssuing(true) }}>
            <Plus />签发令牌
          </Button>
        </CardHeader>
        {error && !issuing ? <CardContent className="pb-4"><ErrorAlert message={error} /></CardContent> : null}
        {!tokens && !error ? <LoadingState label="正在加载令牌…" /> : null}
        {tokens?.length === 0 ? (
          <Empty className="rounded-none border-t">
            <EmptyHeader>
              <EmptyMedia variant="icon"><KeyRound /></EmptyMedia>
              <EmptyTitle>暂无有效令牌</EmptyTitle>
              <EmptyDescription>签发上传令牌后，可通过 apds CLI 在 CI 中自动发布版本。</EmptyDescription>
            </EmptyHeader>
          </Empty>
        ) : null}
        {tokens?.length ? (
          <div tabIndex={0} role="region" aria-label="上传令牌列表" className="overflow-x-auto">
            <Table>
              <TableHeader className="border-t bg-muted/45">
                <TableRow>
                  <TableHead className="pl-4 sm:pl-6">名称</TableHead>
                  <TableHead>令牌前缀</TableHead>
                  <TableHead className="hidden sm:table-cell">创建时间</TableHead>
                  <TableHead className="hidden md:table-cell">上次使用</TableHead>
                  <TableHead className="pr-4 text-right sm:pr-6">操作</TableHead>
                </TableRow>
              </TableHeader>
              <TableBody>
                {tokens.filter((token): token is Distributionv1Token & { id: string } => !!token.id).map(token => (
                  <TableRow key={token.id}>
                    <TableCell className="py-3 pl-4 font-medium whitespace-normal wrap-anywhere sm:pl-6">{token.name}</TableCell>
                    <TableCell><code className="font-mono text-xs text-muted-foreground">{token.prefix}…</code></TableCell>
                    <TableCell className="hidden text-muted-foreground tabular-nums sm:table-cell">
                      {formatDate(token.created_at?.seconds)}
                    </TableCell>
                    <TableCell className="hidden text-muted-foreground tabular-nums md:table-cell">
                      {token.last_used_at?.seconds ? formatRelative(token.last_used_at.seconds) : '尚未使用'}
                    </TableCell>
                    <TableCell className="pr-3 text-right sm:pr-4">
                      <ConfirmAction
                        label="吊销"
                        title="吊销此上传令牌？"
                        description="该令牌会立即失效。此前发布的版本仍按项目规则提供下载。"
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
        <Pagination page={page} pages={pages} total={total} setPage={setPage} />
      </Card>

      <Card>
        <CardHeader>
          <CardTitle role="heading" aria-level={3} className="flex items-center gap-2 text-base">
            <Terminal className="size-4 text-muted-foreground" />CLI / CI 快捷接入
          </CardTitle>
          <CardDescription>使用上面签发的令牌即可在本地或 GitHub Actions 中一键发布版本。</CardDescription>
        </CardHeader>
        <CardContent className="grid gap-3 lg:grid-cols-2">
          <CodeBlock label="Shell / 本地终端" code={cliSnippet('<YOUR_PROJECT_TOKEN>')} />
          <CodeBlock label="GitHub Actions" code={ghActionsSnippet} />
        </CardContent>
      </Card>

      {issuing ? (
        <Modal
          title={secret ? '上传令牌已签发' : '签发上传令牌'}
          description={secret ? '请立即复制令牌或下方命令。关闭窗口后将无法再次查看明文。' : undefined}
          close={close}
          busy={busy}
          className={secret ? 'sm:max-w-lg' : undefined}
        >
          {secret ? (
            <div className="grid gap-4">
              <CopyField label="上传令牌" value={secret} />
              <CodeBlock label="直接可用的 CLI 上传命令" code={cliSnippet(secret)} />
              <DialogFooter><Button onClick={close}>完成</Button></DialogFooter>
            </div>
          ) : (
            <form className="grid gap-4" onSubmit={create}>
              <div className="grid gap-2">
                <Label htmlFor="token-name">令牌名称</Label>
                <Input id="token-name" name="name" placeholder="例如 github-actions" required maxLength={64} pattern="[A-Za-z0-9._\-]+" autoFocus />
                <p className="text-xs text-muted-foreground">仅支持字母、数字、点、下划线和连字符。</p>
              </div>
              {error ? <ErrorAlert message={error} /> : null}
              <DialogFooter>
                <Button variant="outline" type="button" onClick={close} disabled={busy}>取消</Button>
                <Button type="submit" disabled={busy}>{busy ? '正在签发…' : '确认签发'}</Button>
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
}: Omit<DetailProps, 'tab' | 'publicBaseUrl'>) {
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
      if (!updated) throw new Error('服务器未返回更新后的项目。')
      onChanged({ ...updated, id: project.id })
      setWebhookSecret('')
      setClearSecret(false)
      onRefreshProjects()
      notify('项目设置已保存')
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
        notify(`Webhook 测试成功（HTTP ${data.data.status_code}）`)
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
      if (!updated) throw new Error('服务器未返回更新后的项目。')
      onChanged({ ...updated, id: project.id })
      form.reset()
      notify('下载权限已更新，现有临时下载授权已自动失效')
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
      notify(`已删除项目「${project.name}」`)
      onDeleted()
    } catch (err) {
      setDeleteError(errorMessage(err))
    } finally {
      setDeleting(false)
    }
  }

  return (
    <div className="max-w-3xl space-y-5">
      <form className="space-y-5" onSubmit={saveGeneralAndWebhook}>
        <Card>
          <CardHeader>
            <CardTitle role="heading" aria-level={2} className="flex items-center gap-2">
              <Settings2 className="size-4 text-muted-foreground" />基本信息与保留策略
            </CardTitle>
            <CardDescription>自定义项目展示信息、固定短链以及旧构建自动清理上限。</CardDescription>
          </CardHeader>
          <CardContent className="grid gap-4">
            <div className="grid gap-4 sm:grid-cols-2">
              <div className="grid gap-2">
                <Label htmlFor="edit-project-name">项目名称</Label>
                <Input id="edit-project-name" value={name} onChange={e => setName(e.target.value)} maxLength={100} required />
              </div>
              <div className="grid gap-2">
                <Label htmlFor="edit-project-slug">固定入口短链</Label>
                <Input
                  id="edit-project-slug"
                  value={slug}
                  onChange={e => setSlug(e.target.value.toLowerCase())}
                  pattern="[a-z0-9]([a-z0-9\-]{0,62}[a-z0-9])?"
                  maxLength={64}
                  required
                  className="font-mono text-xs"
                />
                <p className="font-mono text-[11px] text-muted-foreground">/p/{slug || 'slug'}</p>
              </div>
            </div>
            <div className="grid gap-2">
              <Label htmlFor="edit-project-desc">项目简介</Label>
              <Textarea
                id="edit-project-desc"
                rows={2}
                maxLength={500}
                value={description}
                onChange={e => setDescription(e.target.value)}
                placeholder="补充项目说明或测试环境备注…"
              />
            </div>
            <div className="grid gap-2 sm:max-w-xs">
              <Label htmlFor="edit-max-builds">最大保留构建数</Label>
              <Input
                id="edit-max-builds"
                type="number"
                min={0}
                max={1000}
                value={maxBuilds}
                onChange={e => setMaxBuilds(e.target.value)}
              />
              <p className="text-xs text-muted-foreground">填 0 表示不限制；设置正整数后将立即并持续自动清理超出的最旧构建。</p>
            </div>
          </CardContent>
        </Card>

        <Card>
          <CardHeader>
            <CardTitle role="heading" aria-level={2} className="flex items-center gap-2">
              <Webhook className="size-4 text-muted-foreground" />Webhook 发布通知
            </CardTitle>
            <CardDescription>
              每次新构建发布成功后，异步向目标地址发送 JSON 事件（<code className="font-mono text-xs">build.published</code>）。
            </CardDescription>
          </CardHeader>
          <CardContent className="grid gap-4">
            <div className="grid gap-2">
              <Label htmlFor="webhook-url">Webhook URL</Label>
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
                <Label htmlFor="webhook-secret">签名密钥（可选）</Label>
                {project.webhook_secret_configured ? (
                  <Badge variant="secondary" className="font-normal">已配置密钥</Badge>
                ) : null}
              </div>
              <Input
                id="webhook-secret"
                type="password"
                autoComplete="new-password"
                value={webhookSecret}
                disabled={clearSecret}
                onChange={e => setWebhookSecret(e.target.value)}
                placeholder={project.webhook_secret_configured ? '留空保持当前密钥不变' : '填写后将在请求头附带 X-APDS-Signature'}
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
                  保存时清空已配置的签名密钥
                </label>
              ) : null}
            </div>

            {webhookResult ? (
              <div className="rounded-lg border bg-muted/35 p-3 text-xs">
                <p className="flex items-center gap-1.5 font-medium text-emerald-700 dark:text-emerald-400">
                  <CheckCircle2 className="size-3.5" />
                  测试推送成功 · HTTP {webhookResult.status_code} · {webhookResult.duration_ms ?? 0} ms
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

            <div className="flex flex-wrap items-center gap-2">
              <Button type="submit" disabled={savingMeta}>
                {savingMeta ? <Loader2 className="motion-safe:animate-spin" /> : null}
                {savingMeta ? '正在保存…' : '保存项目与 Webhook 设置'}
              </Button>
              <Button
                type="button"
                variant="outline"
                disabled={testingWebhook || !webhookUrl.trim()}
                onClick={testWebhook}
              >
                {testingWebhook ? <Loader2 className="motion-safe:animate-spin" /> : <Send />}
                {testingWebhook ? '正在发送…' : '发送测试'}
              </Button>
            </div>
          </CardContent>
        </Card>
      </form>

      <Card>
        <CardHeader>
          <CardTitle role="heading" aria-level={2}>安装链接权限</CardTitle>
          <CardDescription>权限设置适用于项目固定入口及所有历史与新版本。修改后已解锁的浏览器会话会立即失效。</CardDescription>
        </CardHeader>
        <CardContent>
          <form className="grid gap-4" onSubmit={saveAccess}>
            <fieldset className="grid gap-2">
              <legend className="mb-2 text-sm font-medium">下载方式</legend>
              <RadioGroup
                name="download-access"
                value={locked ? 'protected' : 'public'}
                onValueChange={value => setLocked(value === 'protected')}
                className="grid gap-2 sm:grid-cols-2"
              >
                <Label className="flex cursor-pointer items-start gap-3 rounded-lg border p-3 has-data-[state=checked]:border-primary/55 has-data-[state=checked]:bg-muted/50">
                  <RadioGroupItem className="mt-0.5" value="public" />
                  <span className="grid gap-1">
                    <span className="font-medium">公开下载</span>
                    <span className="text-xs leading-5 font-normal text-muted-foreground">持有安装链接即可直接下载</span>
                  </span>
                </Label>
                <Label className="flex cursor-pointer items-start gap-3 rounded-lg border p-3 has-data-[state=checked]:border-primary/55 has-data-[state=checked]:bg-muted/50">
                  <RadioGroupItem className="mt-0.5" value="protected" />
                  <span className="grid gap-1">
                    <span className="font-medium">密码保护</span>
                    <span className="text-xs leading-5 font-normal text-muted-foreground">打开安装页前需验证项目密码</span>
                  </span>
                </Label>
              </RadioGroup>
            </fieldset>
            {locked ? (
              <div className="grid gap-2 sm:max-w-sm">
                <Label htmlFor="download-password">{project.password_protected ? '新下载密码' : '下载密码'}</Label>
                <Input id="download-password" name="password" type="password" autoComplete="new-password" required minLength={8} maxLength={128} placeholder="8 到 128 位字符" />
              </div>
            ) : null}
            {accessError ? <ErrorAlert message={accessError} /> : null}
            <Button type="submit" className="justify-self-start" disabled={savingAccess || (!locked && !project.password_protected)}>
              {savingAccess ? '正在保存…' : '保存权限'}
            </Button>
          </form>
        </CardContent>
      </Card>

      <Card className="border-destructive/35">
        <CardHeader>
          <CardTitle role="heading" aria-level={2} className="flex items-center gap-2 text-destructive">
            <Trash2 className="size-4" />删除项目
          </CardTitle>
          <CardDescription>删除项目会同时移除该项目的全部上传令牌。如项目下仍有构建，可勾选下方选项一并清空。</CardDescription>
        </CardHeader>
        <CardContent className="space-y-4">
          <label className="flex cursor-pointer items-start gap-2.5 text-sm">
            <input
              type="checkbox"
              checked={forceDelete}
              onChange={e => setForceDelete(e.target.checked)}
              className="mt-0.5 size-4 rounded border-input accent-destructive"
            />
            <span className="text-muted-foreground">
              同时删除该项目下的全部构建记录与磁盘安装包（当前共 {project.build_count ?? 0} 个已发布构建）
            </span>
          </label>
          {deleteError ? <ErrorAlert message={deleteError} /> : null}
          <ConfirmAction
            label="删除项目"
            variant="destructive"
            title={`确认删除「${project.name}」？`}
            description={forceDelete
              ? '此操作会彻底删除该项目的全部构建、安装包文件及上传令牌，且无法撤销。'
              : '此操作会移除该项目的全部上传令牌。如项目下仍有构建记录，删除将被阻止。'}
            disabled={deleting}
            onConfirm={removeProject}
          />
        </CardContent>
      </Card>
    </div>
  )
}
