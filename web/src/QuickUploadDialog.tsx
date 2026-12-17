import { useTranslation } from 'react-i18next'
import { useCallback, useEffect, useRef, useState } from 'react'
import type { FormEvent } from 'react'
import {
  FileArchive, FolderPlus, Loader2, RefreshCw, Sparkles, Upload, X,
} from 'lucide-react'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { DialogFooter } from '@/components/ui/dialog'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import { Select, SelectContent, SelectGroup, SelectItem, SelectTrigger, SelectValue } from '@/components/ui/select'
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
import { AccessBadge, AppIcon, ErrorAlert, Modal, UploadStatus } from './ui'
import { ProvisionTypeLabel } from './ProvisionPanel'
import { ShareLinks } from './ShareLinks'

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
  const { t } = useTranslation()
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
      setState({ kind: 'uploading', file, stage: t('upload.stage.grant') })
      const grant = (await client.v1.buildsUploadsCreate(
        { file_name: file.name },
        { signal: controller.signal },
      )).data.data
      if (!grant?.upload_url || !grant.upload_id || grant.upload_method !== 'PUT') {
        throw new Error(t('upload.noGrant'))
      }
      uploadId = grant.upload_id
      stagedUploadIdRef.current = uploadId

      if (grant.max_bytes && file.size > grant.max_bytes) {
        cancelStagedOnServer(uploadId)
        stagedUploadIdRef.current = ''
        throw new Error(t('upload.tooLarge', { size: fileSize(grant.max_bytes) }))
      }

      const target = uploadTarget(grant.upload_url)
      setState({
        kind: 'uploading',
        file,
        stage: t('upload.stage.uploading'),
        progress: { loaded: 0, total: file.size, percent: 0, bytesPerSecond: 0 },
      })
      const sent = await uploadFileWithProgress(
        target.url,
        file,
        progress => setState({ kind: 'uploading', file, stage: t('upload.stage.uploading'), progress }),
        controller.signal,
      )
      if (sent.key !== `builds/${uploadId}/app${ext}`) {
        throw new Error(t('upload.notConfirmed'))
      }

      setState({
        kind: 'uploading',
        file,
        stage: t('quick.stage.inspecting'),
        progress: { loaded: file.size, total: file.size, percent: 100, bytesPerSecond: 0 },
      })
      const inspected = (await client.v1.buildsUploadsInspectCreate(uploadId, { signal: controller.signal })).data.data
      if (!inspected?.upload_id || !inspected.package) {
        throw new Error(t('quick.noInspect'))
      }
      applyInspected(inspected, file.name)
    } catch (err) {
      if (uploadId && stagedUploadIdRef.current === uploadId) {
        cancelStagedOnServer(uploadId)
        stagedUploadIdRef.current = ''
      }
      if (err instanceof DOMException && err.name === 'AbortError') {
        setState({ kind: 'select', error: t('upload.cancelledNotice') })
      } else {
        setState({ kind: 'select', error: errorMessage(err) })
      }
    } finally {
      abortRef.current = null
    }
  }, [applyInspected, cancelStagedOnServer, client, t])

  useEffect(() => {
    if (!initialFile || startedInitialRef.current) return
    // Let StrictMode discard the first mount before requesting an upload grant.
    let cancelled = false
    queueMicrotask(() => {
      if (cancelled) return
      startedInitialRef.current = true
      void startUploadAndInspect(initialFile)
    })
    return () => { cancelled = true }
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
      setState({ kind: 'select', error: t('quick.selectSingle') })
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
        throw new Error(t('quick.noInspect'))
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
      setPreviewError(t('quick.passwordLength'))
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
        throw new Error(t('upload.noInstallUrl'))
      }
      publishedRef.current = true
      stagedUploadIdRef.current = ''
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
      ? (state.result.projectCreated ? t('quick.title.created') : t('upload.publishedTitle'))
      : state.kind === 'preview'
        ? (state.inspected.matched_project ? t('quick.title.confirm') : t('quick.title.confirmCreate'))
        : t('quick.title.select')

  const modalDescription =
    state.kind === 'select'
      ? t('quick.description')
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
              aria-label={t('upload.chooseAria')}
              accept=".ipa,.apk"
              onChange={event => {
                handleSelectFiles(event.target.files)
                event.target.value = ''
              }}
            />
            <span className="grid size-11 place-items-center rounded-xl border bg-background shadow-2xs" aria-hidden="true">
              <Upload className="size-5" />
            </span>
            <span className="font-medium">{t('upload.dropPrompt')}</span>
            <span className="text-xs font-normal text-muted-foreground">{t('quick.dropHint')}</span>
          </Label>
          {state.error ? <ErrorAlert message={state.error} /> : null}
          <DialogFooter>
            <Button variant="outline" type="button" onClick={handleClose}>{t('common.cancel')}</Button>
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

          <UploadStatus stage={state.stage} progress={state.progress} />

          <DialogFooter>
            <Button variant="outline" type="button" onClick={handleCancelUploading}>
              <X />{t('upload.cancelUpload')}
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
              {state.inspected.package?.provision ? (
                <p className="text-xs text-muted-foreground">
                  <ProvisionTypeLabel type={state.inspected.package.provision.type} />
                  {state.inspected.package.provision.devices?.length
                    ? ` · ${t('provision.deviceCount')} ${state.inspected.package.provision.devices.length}`
                    : ''}
                </p>
              ) : null}
            </div>
          </div>

          {state.inspected.matched_project ? (
            <div className="flex flex-col gap-1.5 rounded-xl border border-success/30 bg-success/5 p-3.5">
              <div className="flex flex-wrap items-center justify-between gap-2">
                <span className="flex items-center gap-1.5 text-xs font-medium text-success">
                  <Sparkles className="size-3.5" />
                  {t('quick.matched')}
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
                {t('quick.notMatched')}
              </div>

              <div className="grid gap-3 sm:grid-cols-2">
                <div className="grid gap-1.5">
                  <Label htmlFor="quick-project-name">{t('form.projectName')}</Label>
                  <Input
                    id="quick-project-name"
                    value={projectName}
                    onChange={event => setProjectName(event.target.value)}
                    maxLength={100}
                    required
                    disabled={publishing || rechecking}
                    placeholder={t('form.namePlaceholder')}
                  />
                </div>
                <div className="grid gap-1.5">
                  <Label htmlFor="quick-project-slug">
                    {t('form.slug')} <span className="font-normal text-muted-foreground">{t('common.optional')}</span>
                  </Label>
                  <Input
                    id="quick-project-slug"
                    value={slug}
                    onChange={event => setSlug(event.target.value.toLowerCase())}
                    pattern="[a-z0-9]([a-z0-9\-]{0,62}[a-z0-9])?"
                    maxLength={64}
                    disabled={publishing || rechecking}
                    placeholder={state.inspected.suggested_slug || t('form.slugPlaceholder')}
                    className="font-mono text-xs"
                  />
                  <p className="font-mono text-[11px] text-muted-foreground">
                    /p/{slug || state.inspected.suggested_slug || 'auto-slug'}
                  </p>
                </div>
              </div>

              <div className="grid gap-1.5">
                <Label htmlFor="quick-project-access">{t('form.access')}</Label>
                <Select
                  value={protectedDownload ? 'protected' : 'public'}
                  onValueChange={value => setProtectedDownload(value === 'protected')}
                  disabled={publishing || rechecking}
                >
                  <SelectTrigger id="quick-project-access" className="w-full"><SelectValue /></SelectTrigger>
                  <SelectContent>
                    <SelectGroup>
                      <SelectItem value="public">{t('form.accessPublic')}</SelectItem>
                      <SelectItem value="protected">{t('form.accessProtected')}</SelectItem>
                    </SelectGroup>
                  </SelectContent>
                </Select>
              </div>

              {protectedDownload ? (
                <div className="grid gap-1.5">
                  <Label htmlFor="quick-project-password">{t('form.password')}</Label>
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
                    placeholder={t('form.passwordPlaceholder')}
                  />
                </div>
              ) : null}
            </div>
          )}

          <div className="grid gap-2">
            <Label htmlFor="quick-release-notes">
              {t('upload.releaseNotes')} <span className="font-normal text-muted-foreground">{t('common.optional')}</span>
            </Label>
            <Textarea
              id="quick-release-notes"
              value={notes}
              onChange={event => setNotes(event.target.value)}
              disabled={publishing || rechecking}
              maxLength={4000}
              rows={3}
              placeholder={t('upload.notesPlaceholder')}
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
                  {t('quick.recheck')}
                </Button>
              ) : null}
            </div>
          ) : null}

          <DialogFooter>
            <Button variant="outline" type="button" disabled={busy} onClick={handleClose}>{t('common.cancel')}</Button>
            <Button type="submit" disabled={busy}>
              {publishing ? <Loader2 className="motion-safe:animate-spin" /> : <Upload />}
              {publishing
                ? t('quick.publishing')
                : state.inspected.matched_project
                  ? t('quick.confirm')
                  : t('quick.createAndPublish')}
            </Button>
          </DialogFooter>
        </form>
      ) : null}

      {state.kind === 'published' ? (
        <ShareLinks
          projectUrl={state.result.project?.project_url}
          buildUrl={state.result.installUrl}
          projectId={state.result.project?.id}
          passwordProtected={state.result.project?.password_protected}
          publishedTitle={`${state.result.project?.name || state.result.build?.app_title || ''} ${formatVersion(state.result.build?.bundle_version, state.result.build?.build_number)}`}
          defaultMode="project"
          close={close}
        />
      ) : null}
    </Modal>
  )
}
