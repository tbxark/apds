import { useTranslation } from 'react-i18next'
import { useRef, useState } from 'react'
import type { FormEvent } from 'react'
import { FileArchive, Loader2, Upload, X } from 'lucide-react'
import { Button } from '@/components/ui/button'
import { DialogFooter } from '@/components/ui/dialog'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import { Select, SelectContent, SelectGroup, SelectItem, SelectTrigger, SelectValue } from '@/components/ui/select'
import { Textarea } from '@/components/ui/textarea'
import { cn } from '@/lib/utils'
import type { Api, Distributionv1Build } from './api/swagger/Api'
import {
  errorMessage, fileSize, formatVersion, platforms, uploadFileWithProgress, uploadTarget,
} from './console'
import type { Project, UploadProgress } from './console'
import { ErrorAlert, Modal, ProjectIdentity, UploadStatus } from './ui'
import { ShareLinks } from './ShareLinks'

interface PublishedResult {
  installUrl: string
  build?: Distributionv1Build
}

export default function UploadDialog({ client, projects, initialProject, close, onUploaded }: {
  client: Api<never>
  projects: Project[]
  initialProject?: Project
  close: () => void
  onUploaded?: (project: Project) => void
}) {
  const { t } = useTranslation()
  const [id, setID] = useState(initialProject?.id ?? (projects.length === 1 ? projects[0].id : ''))
  const [stage, setStage] = useState('')
  const [published, setPublished] = useState<PublishedResult>()
  const project = projects.find(item => item.id === id)
  const context = published ? project : initialProject

  return (
    <Modal title={published ? t('upload.publishedTitle') : t('upload.title')} close={close} busy={!!stage}>
      {context ? (
        <div className="rounded-lg border bg-muted/45 p-3">
          <ProjectIdentity project={context} />
        </div>
      ) : null}
      {!initialProject && !published ? (
        <div className="grid gap-2">
          <Label htmlFor="upload-project">{t('upload.targetProject')}</Label>
          <Select value={id} disabled={!!stage} onValueChange={setID}>
            <SelectTrigger id="upload-project" className="w-full"><SelectValue placeholder={t('upload.selectProject')} /></SelectTrigger>
            <SelectContent>
              <SelectGroup>
                {projects.map(item => (
                  <SelectItem key={item.id} value={item.id}>
                    <span className="truncate">{item.name} · {item.bundle_id} · {item.platform === platforms.ios ? 'iOS' : 'Android'}</span>
                  </SelectItem>
                ))}
              </SelectGroup>
            </SelectContent>
          </Select>
        </div>
      ) : null}
      {published && project ? (
        <ShareLinks
          buildUrl={published.installUrl}
          passwordProtected={project.password_protected}
          publishedTitle={`${published.build?.app_title || project.name} ${formatVersion(published.build?.bundle_version, published.build?.build_number)}`}
          close={close}
        />
      ) : project ? (
        <UploadForm
          key={project.id}
          project={project}
          client={client}
          stage={stage}
          setStage={setStage}
          close={close}
          complete={result => {
            setPublished(result)
            onUploaded?.(project)
          }}
        />
      ) : null}
    </Modal>
  )
}

function UploadForm({ project, client, stage, setStage, close, complete }: {
  project: Project
  client: Api<never>
  stage: string
  setStage: (stage: string) => void
  close: () => void
  complete: (result: PublishedResult) => void
}) {
  const { t } = useTranslation()
  const [file, setFile] = useState<File>()
  const [notes, setNotes] = useState('')
  const [dragging, setDragging] = useState(false)
  const [progress, setProgress] = useState<UploadProgress>()
  const [error, setError] = useState('')
  const abortRef = useRef<AbortController | null>(null)
  const extension = project.platform === platforms.ios ? '.ipa' : '.apk'

  function selectFile(value?: File) {
    setFile(value)
    setError('')
    setProgress(undefined)
  }

  function cancelUpload() {
    abortRef.current?.abort()
  }

  async function upload(event: FormEvent<HTMLFormElement>) {
    event.preventDefault()
    if (!file || stage) return
    setError('')
    setProgress(undefined)
    if (!file.name.toLowerCase().endsWith(extension) || !file.size) {
      setError(t('upload.chooseNonEmpty', { ext: extension }))
      return
    }
    const controller = new AbortController()
    abortRef.current = controller
    try {
      setStage(t('upload.stage.grant'))
      const grant = (await client.v1.buildsUploadsCreate(
        { file_name: file.name, project_id: project.id },
        { signal: controller.signal },
      )).data.data
      if (!grant?.upload_url || !grant.upload_id || grant.upload_method !== 'PUT') {
        throw new Error(t('upload.noGrant'))
      }
      if (grant.max_bytes && file.size > grant.max_bytes) {
        throw new Error(t('upload.tooLarge', { size: fileSize(grant.max_bytes) }))
      }
      const target = uploadTarget(grant.upload_url)
      setStage(t('upload.stage.uploading'))
      setProgress({ loaded: 0, total: file.size, percent: 0, bytesPerSecond: 0 })
      const sent = await uploadFileWithProgress(target.url, file, setProgress, controller.signal)
      if (sent.key !== `builds/${grant.upload_id}/app${extension}`) {
        throw new Error(t('upload.notConfirmed'))
      }
      setStage(t('upload.stage.finalizing'))
      const finalized = (await client.v1.buildsUploadsFinalizeCreate(
        grant.upload_id,
        { release_notes: notes.trim() },
        { signal: controller.signal },
      )).data.data
      if (!finalized?.install_url) throw new Error(t('upload.noInstallUrl'))
      complete({ installUrl: finalized.install_url, build: finalized.build })
    } catch (err) {
      if (err instanceof DOMException && err.name === 'AbortError') {
        setError(t('upload.cancelledNotice'))
      } else {
        setError(errorMessage(err))
      }
    } finally {
      abortRef.current = null
      setStage('')
    }
  }

  return (
    <form className="grid gap-4" onSubmit={upload}>
      <Label
        className={cn(
          'relative grid min-h-34 cursor-pointer place-items-center content-center gap-2 rounded-xl border border-dashed bg-muted/30 px-4 py-5 text-center text-sm transition-colors hover:border-foreground/40 focus-within:ring-2 focus-within:ring-ring/50',
          dragging && 'border-foreground bg-accent',
          !!stage && 'pointer-events-none opacity-65',
        )}
        onDragOver={event => { event.preventDefault(); if (!stage) setDragging(true) }}
        onDragLeave={() => setDragging(false)}
        onDrop={event => { event.preventDefault(); setDragging(false); if (!stage) selectFile(event.dataTransfer.files[0]) }}
      >
        <Input
          type="file"
          className="absolute inset-0 h-full cursor-pointer opacity-0"
          aria-label={t('upload.chooseAria')}
          accept={extension}
          disabled={!!stage}
          onChange={event => selectFile(event.target.files?.[0])}
        />
        <span className="grid size-10 place-items-center rounded-xl border bg-background shadow-2xs" aria-hidden="true">
          {file ? <FileArchive className="size-4" /> : <Upload className="size-4" />}
        </span>
        <span className="max-w-full font-medium wrap-anywhere">{file?.name ?? t('upload.dropPrompt')}</span>
        <span className="text-xs font-normal text-muted-foreground">
          {file ? fileSize(file.size) : t('upload.onlyExt', { ext: extension })}
        </span>
      </Label>

      <div className="grid gap-2">
        <Label htmlFor="upload-release-notes">{t('upload.releaseNotes')} <span className="font-normal text-muted-foreground">{t('common.optional')}</span></Label>
        <Textarea
          id="upload-release-notes"
          value={notes}
          onChange={event => setNotes(event.target.value)}
          disabled={!!stage}
          maxLength={4000}
          rows={3}
          placeholder={t('upload.notesPlaceholder')}
        />
      </div>

      {stage ? <UploadStatus stage={stage} progress={progress} /> : null}

      {error ? <ErrorAlert message={error} /> : null}

      <DialogFooter>
        {stage ? (
          <Button variant="outline" type="button" onClick={cancelUpload}><X />{t('upload.cancelUpload')}</Button>
        ) : (
          <Button variant="outline" type="button" onClick={close}>{t('common.cancel')}</Button>
        )}
        <Button type="submit" disabled={!file || !!stage}>
          {stage ? <Loader2 className="motion-safe:animate-spin" /> : <Upload />}
          {stage ? t('upload.processing') : t('upload.submit')}
        </Button>
      </DialogFooter>
    </form>
  )
}
