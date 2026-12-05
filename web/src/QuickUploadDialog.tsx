import { useCallback, useEffect, useRef, useState } from 'react'
import type { FormEvent } from 'react'
import {
  ArrowUpRight, CheckCircle2, FileArchive, FolderPlus, Loader2, QrCode, RefreshCw, Sparkles, Upload, X,
} from 'lucide-react'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { DialogFooter } from '@/components/ui/dialog'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/components/ui/select'
import { Tabs, TabsList, TabsTrigger } from '@/components/ui/tabs'
import { Textarea } from '@/components/ui/textarea'
import { cn } from '@/lib/utils'
import type {
  Api,
  Distributionv1Build,
  Distributionv1InspectBuildUploadResponse,
  Distributionv1UploadProject,
} from './api/swagger/Api'
import {
  errorMessage, fileSize, formatVersion, platformName, uploadFileWithProgress, uploadTarget, validatePackageFile,
} from './console'
import type { UploadProgress } from './console'
import { AccessBadge, AppIcon, CopyField, ErrorAlert, Modal, QRCodeBox } from './ui'

interface PublishedResult {
  installUrl: string
  build?: Distributionv1Build
  project?: Distributionv1UploadProject
  projectCreated?: boolean
}

type StageState =
  | { kind: 'select'; error?: string }
  | { kind: 'uploading'; file: File; stage: string; progress?: UploadProgress }
  | { kind: 'preview'; inspected: Distributionv1InspectBuildUploadResponse; fileName: string }
  | { kind: 'published'; result: PublishedResult }

export default function QuickUploadDialog({
  client,
  initialFile,
  close,
  onPublished,
}: {
  client: Api<never>
  initialFile?: File
  close: () => void
  onPublished: () => void
}) {
  const [state, setState] = useState<StageState>(() => ({ kind: 'select' }))
  const [dragging, setDragging] = useState(false)
  const [notes, setNotes] = useState('')
  const [projectName, setProjectName] = useState('')
  const [slug, setSlug] = useState('')
  const [protectedDownload, setProtectedDownload] = useState(false)
  const [password, setPassword] = useState('')
  const [publishing, setPublishing] = useState(false)
  const [rechecking, setRechecking] = useState(false)
  const [previewError, setPreviewError] = useState('')
  const [shareMode, setShareMode] = useState<'project' | 'build'>('project')

  const abortRef = useRef<AbortController | null>(null)
  const stagedUploadIdRef = useRef<string>('')
  const publishedRef = useRef(false)
  const startedInitialRef = useRef(false)

  const cancelStagedOnServer = useCallback((uploadId: string) => {
    if (!uploadId) return
    client.v1.buildsUploadsCancelCreate(uploadId).catch(() => {})
  }, [client])

  const applyInspected = useCallback((inspected: Distributionv1InspectBuildUploadResponse, fileName: string) => {
    setPreviewError('')
    setProjectName(inspected.package?.app_title?.slice(0, 100) ?? '')
    setSlug('')
    setProtectedDownload(false)
    setPassword('')
    setState({ kind: 'preview', inspected, fileName })
  }, [])

  const startUploadAndInspect = useCallback(async (file: File) => {
    const validationErr = validatePackageFile(file)
    if (validationErr) {
      setState({ kind: 'select', error: validationErr })
      return
    }
    if (stagedUploadIdRef.current) {
      cancelStagedOnServer(stagedUploadIdRef.current)
      stagedUploadIdRef.current = ''
    }

    const controller = new AbortController()
    abortRef.current = controller
    const ext = file.name.toLowerCase().endsWith('.ipa') ? '.ipa' : '.apk'
    let uploadId = ''

    try {
      setState({ kind: 'uploading', file, stage: '正在申请上传授权…' })
      const grant = (await client.v1.buildsUploadsCreate(
        { file_name: file.name },
        { signal: controller.signal },
      )).data.data
      if (!grant?.upload_url || !grant.upload_id || grant.upload_method !== 'PUT') {
        throw new Error('服务器未返回上传授权。')
      }
      uploadId = grant.upload_id
      stagedUploadIdRef.current = uploadId

      if (grant.max_bytes && file.size > grant.max_bytes) {
        cancelStagedOnServer(uploadId)
        stagedUploadIdRef.current = ''
        throw new Error(`安装包超过 ${fileSize(grant.max_bytes)} 上限。`)
      }

      const target = uploadTarget(grant.upload_url)
      setState({
        kind: 'uploading',
        file,
        stage: '正在上传安装包…',
        progress: { loaded: 0, total: file.size, percent: 0, bytesPerSecond: 0 },
      })
      const sent = await uploadFileWithProgress(
        target.url,
        file,
        progress => setState({ kind: 'uploading', file, stage: '正在上传安装包…', progress }),
        controller.signal,
      )
      if (sent.key !== `builds/${uploadId}/app${ext}`) {
        throw new Error('服务器未确认已接收安装包。')
      }

      setState({
        kind: 'uploading',
        file,
        stage: '正在解析包体信息…',
        progress: { loaded: file.size, total: file.size, percent: 100, bytesPerSecond: 0 },
      })
      const inspected = (await client.v1.buildsUploadsInspectCreate(uploadId, { signal: controller.signal })).data.data
      if (!inspected?.upload_id || !inspected.package) {
        throw new Error('服务器未返回包体解析结果。')
      }
      applyInspected(inspected, file.name)
    } catch (err) {
      if (uploadId && stagedUploadIdRef.current === uploadId) {
        cancelStagedOnServer(uploadId)
        stagedUploadIdRef.current = ''
      }
      if (err instanceof DOMException && err.name === 'AbortError') {
        setState({ kind: 'select', error: '上传已取消。' })
      } else {
        setState({ kind: 'select', error: errorMessage(err) })
      }
    } finally {
      abortRef.current = null
    }
  }, [applyInspected, cancelStagedOnServer, client])

  useEffect(() => {
    if (initialFile && !startedInitialRef.current) {
      startedInitialRef.current = true
      void startUploadAndInspect(initialFile)
    }
  }, [initialFile, startUploadAndInspect])

  useEffect(() => () => {
    abortRef.current?.abort()
    if (stagedUploadIdRef.current && !publishedRef.current) {
      cancelStagedOnServer(stagedUploadIdRef.current)
      stagedUploadIdRef.current = ''
    }
  }, [cancelStagedOnServer])

  function handleClose() {
    if (publishing || rechecking || state.kind === 'uploading') return
    if (stagedUploadIdRef.current && !publishedRef.current) {
      cancelStagedOnServer(stagedUploadIdRef.current)
      stagedUploadIdRef.current = ''
    }
    close()
  }

  function handleCancelUploading() {
    abortRef.current?.abort()
  }

  function handleSelectFiles(files: FileList | null) {
    if (!files || files.length === 0) return
    if (files.length > 1) {
      setState({ kind: 'select', error: '仅支持单文件极速上传，请一次选择一个 .ipa 或 .apk 文件。' })
      return
    }
    void startUploadAndInspect(files[0])
  }

  async function handleRecheck() {
    if (state.kind !== 'preview' || !state.inspected.upload_id) return
    setRechecking(true)
    setPreviewError('')
    try {
      const inspected = (await client.v1.buildsUploadsInspectCreate(state.inspected.upload_id)).data.data
      if (!inspected?.upload_id || !inspected.package) {
        throw new Error('服务器未返回包体解析结果。')
      }
      applyInspected(inspected, state.fileName)
    } catch (err) {
      setPreviewError(errorMessage(err))
    } finally {
      setRechecking(false)
    }
  }

  async function handlePublish(event: FormEvent<HTMLFormElement>) {
    event.preventDefault()
    if (state.kind !== 'preview' || !state.inspected.upload_id || publishing) return

    const isNewProject = !state.inspected.matched_project
    if (isNewProject && protectedDownload && (password.length < 8 || password.length > 128)) {
      setPreviewError('下载密码长度需为 8 到 128 位字符。')
      return
    }

    setPublishing(true)
    setPreviewError('')
    try {
      const payload = isNewProject
        ? {
            release_notes: notes.trim(),
            expect_new_project: true,
            create_project: {
              name: projectName.trim(),
              slug: slug.trim().toLowerCase(),
              password: protectedDownload ? password : '',
            },
          }
        : {
            release_notes: notes.trim(),
          }
      const finalized = (await client.v1.buildsUploadsFinalizeCreate(
        state.inspected.upload_id,
        payload,
      )).data.data
      if (!finalized?.install_url) {
        throw new Error('服务器未返回安装链接。')
      }
      publishedRef.current = true
      stagedUploadIdRef.current = ''
      setShareMode(finalized.project?.project_url ? 'project' : 'build')
      setState({
        kind: 'published',
        result: {
          installUrl: finalized.install_url,
          build: finalized.build,
          project: finalized.project,
          projectCreated: finalized.project_created,
        },
      })
      onPublished()
    } catch (err) {
      setPreviewError(errorMessage(err))
    } finally {
      setPublishing(false)
    }
  }

  const busy = state.kind === 'uploading' || publishing || rechecking
  const modalTitle =
    state.kind === 'published'
      ? (state.result.projectCreated ? '项目已创建并发布构建' : '构建已发布')
      : state.kind === 'preview'
        ? (state.inspected.matched_project ? '确认发布构建' : '确认新建项目并发布')
        : '极速上传安装包'

  const modalDescription =
    state.kind === 'select'
      ? '直接选择或拖入 .ipa / .apk，系统将自动解析包体并匹配已有项目或引导新建项目。'
      : undefined

  return (
    <Modal title={modalTitle} description={modalDescription} close={handleClose} busy={busy}>
      {state.kind === 'select' ? (
        <div className="grid gap-4">
          <Label
            className={cn(
              'relative grid min-h-40 cursor-pointer place-items-center content-center gap-2 rounded-xl border border-dashed bg-muted/30 px-4 py-6 text-center text-sm transition-colors hover:border-foreground/40 focus-within:ring-2 focus-within:ring-ring/50',
              dragging && 'border-foreground bg-accent',
            )}
            onDragOver={event => { event.preventDefault(); setDragging(true) }}
            onDragLeave={() => setDragging(false)}
            onDrop={event => {
              event.preventDefault()
              setDragging(false)
              handleSelectFiles(event.dataTransfer.files)
            }}
          >
            <Input
              type="file"
              className="absolute inset-0 h-full cursor-pointer opacity-0"
              aria-label="选择安装包"
              accept=".ipa,.apk"
              onChange={event => {
                handleSelectFiles(event.target.files)
                event.target.value = ''
              }}
            />
            <span className="grid size-11 place-items-center rounded-xl border bg-background shadow-2xs" aria-hidden="true">
              <Upload className="size-5" />
            </span>
            <span className="font-medium">点击选择或拖拽安装包到此处</span>
            <span className="text-xs font-normal text-muted-foreground">支持单个 .ipa 或 .apk 文件，选定后立即上传解析</span>
          </Label>
          {state.error ? <ErrorAlert message={state.error} /> : null}
          <DialogFooter>
            <Button variant="outline" type="button" onClick={handleClose}>取消</Button>
          </DialogFooter>
        </div>
      ) : null}

      {state.kind === 'uploading' ? (
        <div className="grid gap-4">
          <div className="flex items-center gap-3 rounded-xl border bg-muted/35 p-3.5">
            <span className="grid size-10 shrink-0 place-items-center rounded-lg border bg-background">
              <FileArchive className="size-4 text-muted-foreground" />
            </span>
            <div className="min-w-0 flex-1">
              <p className="truncate text-sm font-medium">{state.file.name}</p>
              <p className="text-xs text-muted-foreground tabular-nums">{fileSize(state.file.size)}</p>
            </div>
          </div>

          <div className="space-y-2 rounded-lg border bg-muted/35 p-3.5" role="status">
            <div className="flex items-center justify-between gap-2 text-xs">
              <span className="flex items-center gap-1.5 font-medium">
                <Loader2 className="size-3.5 motion-safe:animate-spin" />
                {state.stage}
              </span>
              {state.progress ? (
                <span className="font-mono text-muted-foreground tabular-nums">
                  {state.progress.percent}% · {fileSize(state.progress.loaded)} / {fileSize(state.progress.total)}
                  {state.progress.bytesPerSecond > 0 ? ` (${fileSize(state.progress.bytesPerSecond)}/s)` : ''}
                </span>
              ) : null}
            </div>
            <div className="h-1.5 w-full overflow-hidden rounded-full bg-muted">
              <div
                className="h-full rounded-full bg-primary transition-[width] duration-150"
                style={{ width: `${state.progress ? state.progress.percent : 15}%` }}
              />
            </div>
          </div>

          <DialogFooter>
            <Button variant="outline" type="button" onClick={handleCancelUploading}>
              <X />取消上传
            </Button>
          </DialogFooter>
        </div>
      ) : null}

      {state.kind === 'preview' ? (
        <form className="grid gap-4" onSubmit={handlePublish}>
          <div className="flex items-start gap-3.5 rounded-xl border bg-muted/35 p-3.5">
            <AppIcon
              iconUrl={state.inspected.package?.icon_data_url}
              platform={state.inspected.package?.platform}
              alt={state.inspected.package?.app_title ?? ''}
              size="lg"
            />
            <div className="min-w-0 flex-1 space-y-1">
              <div className="flex flex-wrap items-center gap-2">
                <p className="truncate text-base font-semibold">
                  {state.inspected.package?.app_title || state.inspected.package?.bundle_id}
                </p>
                <Badge variant="outline" className="bg-background text-[11px] font-normal">
                  {platformName(state.inspected.package?.platform)}
                </Badge>
              </div>
              <p className="truncate font-mono text-xs text-muted-foreground">
                {state.inspected.package?.bundle_id}
              </p>
              <p className="text-xs text-muted-foreground tabular-nums">
                {formatVersion(state.inspected.package?.bundle_version, state.inspected.package?.build_number)}
                {' · '}
                {fileSize(state.inspected.package?.file_size ?? 0)}
              </p>
            </div>
          </div>

          {state.inspected.matched_project ? (
            <div className="space-y-1.5 rounded-xl border border-emerald-500/30 bg-emerald-500/5 p-3.5">
              <div className="flex flex-wrap items-center justify-between gap-2">
                <span className="flex items-center gap-1.5 text-xs font-medium text-emerald-700 dark:text-emerald-400">
                  <Sparkles className="size-3.5" />
                  已匹配已有项目
                </span>
                <AccessBadge protectedDownload={state.inspected.matched_project.password_protected} />
              </div>
              <div className="flex flex-wrap items-center gap-2 text-sm">
                <span className="font-medium">{state.inspected.matched_project.name}</span>
                {state.inspected.matched_project.slug ? (
                  <code className="rounded bg-background px-1.5 py-0.5 font-mono text-xs text-muted-foreground ring-1 ring-border">
                    /p/{state.inspected.matched_project.slug}
                  </code>
                ) : null}
              </div>
            </div>
          ) : (
            <div className="space-y-3 rounded-xl border bg-muted/20 p-3.5">
              <div className="flex items-center gap-1.5 text-xs font-medium text-foreground">
                <FolderPlus className="size-3.5 text-muted-foreground" />
                未找到匹配项目 · 发布时将自动创建新项目
              </div>

              <div className="grid gap-3 sm:grid-cols-2">
                <div className="grid gap-1.5">
                  <Label htmlFor="quick-project-name">项目名称</Label>
                  <Input
                    id="quick-project-name"
                    value={projectName}
                    onChange={event => setProjectName(event.target.value)}
                    maxLength={100}
                    required
                    disabled={publishing || rechecking}
                    placeholder="例如 Demo App"
                  />
                </div>
                <div className="grid gap-1.5">
                  <Label htmlFor="quick-project-slug">
                    自定义短链 <span className="font-normal text-muted-foreground">（可选）</span>
                  </Label>
                  <Input
                    id="quick-project-slug"
                    value={slug}
                    onChange={event => setSlug(event.target.value.toLowerCase())}
                    pattern="[a-z0-9]([a-z0-9\-]{0,62}[a-z0-9])?"
                    maxLength={64}
                    disabled={publishing || rechecking}
                    placeholder={state.inspected.suggested_slug || '留空自动生成'}
                    className="font-mono text-xs"
                  />
                  <p className="font-mono text-[11px] text-muted-foreground">
                    /p/{slug || state.inspected.suggested_slug || 'auto-slug'}
                  </p>
                </div>
              </div>

              <div className="grid gap-1.5">
                <Label htmlFor="quick-project-access">下载权限</Label>
                <Select
                  value={protectedDownload ? 'protected' : 'public'}
                  onValueChange={value => setProtectedDownload(value === 'protected')}
                  disabled={publishing || rechecking}
                >
                  <SelectTrigger id="quick-project-access" className="w-full"><SelectValue /></SelectTrigger>
                  <SelectContent>
                    <SelectItem value="public">公开下载（持有链接即可安装）</SelectItem>
                    <SelectItem value="protected">密码保护（下载前需验证密码）</SelectItem>
                  </SelectContent>
                </Select>
              </div>

              {protectedDownload ? (
                <div className="grid gap-1.5">
                  <Label htmlFor="quick-project-password">下载密码</Label>
                  <Input
                    id="quick-project-password"
                    type="password"
                    autoComplete="new-password"
                    value={password}
                    onChange={event => setPassword(event.target.value)}
                    minLength={8}
                    maxLength={128}
                    required
                    disabled={publishing || rechecking}
                    placeholder="8 到 128 位字符"
                  />
                </div>
              ) : null}
            </div>
          )}

          <div className="grid gap-2">
            <Label htmlFor="quick-release-notes">
              更新日志 <span className="font-normal text-muted-foreground">（可选）</span>
            </Label>
            <Textarea
              id="quick-release-notes"
              value={notes}
              onChange={event => setNotes(event.target.value)}
              disabled={publishing || rechecking}
              maxLength={4000}
              rows={3}
              placeholder="记录本次构建的新特性、修复内容或测试注意点…"
            />
          </div>

          {previewError ? (
            <div className="space-y-2">
              <ErrorAlert message={previewError} />
              {!state.inspected.matched_project ? (
                <Button
                  type="button"
                  variant="outline"
                  size="sm"
                  disabled={rechecking || publishing}
                  onClick={() => void handleRecheck()}
                >
                  <RefreshCw className={cn('size-3.5', rechecking && 'motion-safe:animate-spin')} />
                  重新检测项目状态
                </Button>
              ) : null}
            </div>
          ) : null}

          <DialogFooter>
            <Button variant="outline" type="button" disabled={busy} onClick={handleClose}>取消</Button>
            <Button type="submit" disabled={busy}>
              {publishing ? <Loader2 className="motion-safe:animate-spin" /> : <Upload />}
              {publishing
                ? '正在发布…'
                : state.inspected.matched_project
                  ? '确认发布'
                  : '创建并发布'}
            </Button>
          </DialogFooter>
        </form>
      ) : null}

      {state.kind === 'published' ? (() => {
        const { result } = state
        const projectUrl = result.project?.project_url
        const buildUrl = result.installUrl
        const hasBoth = Boolean(projectUrl && buildUrl)
        const activeUrl = shareMode === 'project' && projectUrl ? projectUrl : buildUrl
        return (
          <div className="grid gap-4">
            {hasBoth ? (
              <Tabs value={shareMode} onValueChange={v => setShareMode(v === 'project' ? 'project' : 'build')}>
                <TabsList className="grid w-full grid-cols-2">
                  <TabsTrigger value="project">项目固定最新版</TabsTrigger>
                  <TabsTrigger value="build">当前版本直链</TabsTrigger>
                </TabsList>
              </Tabs>
            ) : null}
            <div className="flex flex-col items-center gap-3 rounded-xl border bg-muted/35 p-4 text-center">
              <QRCodeBox value={activeUrl} size={168} />
              <div className="space-y-1">
                <p className="flex items-center justify-center gap-1.5 text-sm font-medium">
                  <CheckCircle2 className="size-4 text-emerald-600 dark:text-emerald-400" />
                  {result.project?.name || result.build?.app_title}{' '}
                  {formatVersion(result.build?.bundle_version, result.build?.build_number)}
                </p>
                <p className="flex items-center justify-center gap-1 text-xs text-muted-foreground">
                  <QrCode className="size-3" />
                  {shareMode === 'project' && projectUrl ? '固定入口，始终指向最新构建' : '使用手机扫码或复制下方链接分享安装'}
                </p>
                {result.project?.password_protected ? (
                  <p className="text-xs text-muted-foreground">该项目已启用密码保护，下载前需输入项目密码。</p>
                ) : null}
              </div>
            </div>
            <CopyField label={shareMode === 'project' && projectUrl ? '项目固定链接' : '版本安装链接'} value={activeUrl} />
            <DialogFooter className="sm:justify-between">
              {result.project?.id ? (
                <Button
                  variant="ghost"
                  type="button"
                  onClick={() => {
                    const pid = result.project?.id
                    close()
                    if (pid) window.location.hash = `#projects/${pid}`
                  }}
                >
                  查看项目
                </Button>
              ) : <span />}
              <div className="flex flex-wrap items-center gap-2">
                <Button asChild variant="outline">
                  <a href={activeUrl} target="_blank" rel="noreferrer">打开安装页<ArrowUpRight /></a>
                </Button>
                <Button type="button" onClick={close}>完成</Button>
              </div>
            </DialogFooter>
          </div>
        )
      })() : null}
    </Modal>
  )
}
