import { useRef, useState } from 'react'
import type { FormEvent } from 'react'
import { ArrowUpRight, CheckCircle2, FileArchive, Loader2, Upload, X } from 'lucide-react'
import { Button } from '@/components/ui/button'
import { DialogFooter } from '@/components/ui/dialog'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/components/ui/select'
import { Textarea } from '@/components/ui/textarea'
import { cn } from '@/lib/utils'
import type { Api, Distributionv1Build } from './api/swagger/Api'
import {
  errorMessage, fileSize, formatVersion, platforms, uploadFileWithProgress, uploadTarget,
} from './console'
import type { Project, UploadProgress } from './console'
import { CopyField, ErrorAlert, Modal, ProjectIdentity, QRCodeBox } from './ui'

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
  const [id, setID] = useState(initialProject?.id ?? (projects.length === 1 ? projects[0].id : ''))
  const [stage, setStage] = useState('')
  const [published, setPublished] = useState<PublishedResult>()
  const project = projects.find(item => item.id === id)
  const context = published ? project : initialProject

  return (
    <Modal title={published ? '构建已发布' : '上传构建'} close={close} busy={!!stage}>
      {context ? (
        <div className="rounded-lg border bg-muted/45 p-3">
          <ProjectIdentity project={context} />
        </div>
      ) : null}
      {!initialProject && !published ? (
        <div className="grid gap-2">
          <Label htmlFor="upload-project">目标项目</Label>
          <Select value={id} disabled={!!stage} onValueChange={setID}>
            <SelectTrigger id="upload-project" className="w-full"><SelectValue placeholder="选择一个项目" /></SelectTrigger>
            <SelectContent>
              {projects.map(item => (
                <SelectItem key={item.id} value={item.id}>
                  <span className="truncate">{item.name} · {item.bundle_id} · {item.platform === platforms.ios ? 'iOS' : 'Android'}</span>
                </SelectItem>
              ))}
            </SelectContent>
          </Select>
        </div>
      ) : null}
      {published && project ? (
        <div className="grid gap-4">
          <div className="flex flex-col items-center gap-3 rounded-xl border bg-muted/35 p-4 text-center">
            <QRCodeBox value={published.installUrl} size={160} />
            <div className="space-y-0.5">
              <p className="flex items-center justify-center gap-1.5 text-sm font-medium">
                <CheckCircle2 className="size-4 text-emerald-600 dark:text-emerald-400" />
                {published.build?.app_title || project.name} {formatVersion(published.build?.bundle_version, published.build?.build_number)}
              </p>
              <p className="text-xs text-muted-foreground">使用手机扫码或复制下方链接分享安装</p>
            </div>
          </div>
          <CopyField label="安装链接" value={published.installUrl} />
          <DialogFooter>
            <Button asChild variant="outline">
              <a href={published.installUrl} target="_blank" rel="noreferrer">打开安装页<ArrowUpRight /></a>
            </Button>
            <Button type="button" onClick={close}>完成</Button>
          </DialogFooter>
        </div>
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
      setError(`请选择非空的 ${extension} 文件。`)
      return
    }
    const controller = new AbortController()
    abortRef.current = controller
    try {
      setStage('正在申请上传授权…')
      const grant = (await client.v1.buildsUploadsCreate(
        { file_name: file.name, project_id: project.id },
        { signal: controller.signal },
      )).data.data
      if (!grant?.upload_url || !grant.upload_id || grant.upload_method !== 'PUT') {
        throw new Error('服务器未返回上传授权。')
      }
      if (grant.max_bytes && file.size > grant.max_bytes) {
        throw new Error(`安装包超过 ${fileSize(grant.max_bytes)} 上限。`)
      }
      const target = uploadTarget(grant.upload_url)
      setStage('正在上传安装包…')
      setProgress({ loaded: 0, total: file.size, percent: 0, bytesPerSecond: 0 })
      const sent = await uploadFileWithProgress(target.url, file, setProgress, controller.signal)
      if (sent.key !== `builds/${grant.upload_id}/app${extension}`) {
        throw new Error('服务器未确认已接收安装包。')
      }
      setStage('正在解析包体与发布…')
      const finalized = (await client.v1.buildsUploadsFinalizeCreate(
        grant.upload_id,
        { release_notes: notes.trim() },
        { signal: controller.signal },
      )).data.data
      if (!finalized?.install_url) throw new Error('服务器未返回安装链接。')
      complete({ installUrl: finalized.install_url, build: finalized.build })
    } catch (err) {
      if (err instanceof DOMException && err.name === 'AbortError') {
        setError('上传已取消。')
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
          aria-label="选择安装包"
          accept={extension}
          disabled={!!stage}
          onChange={event => selectFile(event.target.files?.[0])}
        />
        <span className="grid size-10 place-items-center rounded-xl border bg-background shadow-2xs" aria-hidden="true">
          {file ? <FileArchive className="size-4" /> : <Upload className="size-4" />}
        </span>
        <span className="max-w-full font-medium wrap-anywhere">{file?.name ?? '点击选择或拖拽安装包到此处'}</span>
        <span className="text-xs font-normal text-muted-foreground">
          {file ? fileSize(file.size) : `仅支持 ${extension} 安装包`}
        </span>
      </Label>

      <div className="grid gap-2">
        <Label htmlFor="upload-release-notes">更新日志 <span className="font-normal text-muted-foreground">（可选）</span></Label>
        <Textarea
          id="upload-release-notes"
          value={notes}
          onChange={event => setNotes(event.target.value)}
          disabled={!!stage}
          maxLength={4000}
          rows={3}
          placeholder="记录本次构建的新特性、修复内容或测试注意点…"
        />
      </div>

      {stage ? (
        <div className="space-y-2 rounded-lg border bg-muted/35 p-3" role="status">
          <div className="flex items-center justify-between gap-2 text-xs">
            <span className="flex items-center gap-1.5 font-medium">
              <Loader2 className="size-3.5 motion-safe:animate-spin" />
              {stage}
            </span>
            {progress ? (
              <span className="font-mono text-muted-foreground tabular-nums">
                {progress.percent}% · {fileSize(progress.loaded)} / {fileSize(progress.total)}
                {progress.bytesPerSecond > 0 ? ` (${fileSize(progress.bytesPerSecond)}/s)` : ''}
              </span>
            ) : null}
          </div>
          <div className="h-1.5 w-full overflow-hidden rounded-full bg-muted">
            <div
              className="h-full rounded-full bg-primary transition-[width] duration-150"
              style={{ width: `${progress ? progress.percent : 15}%` }}
            />
          </div>
        </div>
      ) : null}

      {error ? <ErrorAlert message={error} /> : null}

      <DialogFooter>
        {stage ? (
          <Button variant="outline" type="button" onClick={cancelUpload}><X />取消上传</Button>
        ) : (
          <Button variant="outline" type="button" onClick={close}>取消</Button>
        )}
        <Button type="submit" disabled={!file || !!stage}>
          {stage ? <Loader2 className="motion-safe:animate-spin" /> : <Upload />}
          {stage ? '处理中…' : '上传并发布'}
        </Button>
      </DialogFooter>
    </form>
  )
}
