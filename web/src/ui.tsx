import { useLayoutEffect, useMemo, useRef, useState } from 'react'
import type { ReactNode } from 'react'
import {
  Apple, ArrowUpRight, Check, ChevronLeft, ChevronRight, CircleAlert, Copy,
  Globe2, Loader2, LockKeyhole, Package2, QrCode, Smartphone,
} from 'lucide-react'
import { encode } from 'uqr'
import { Alert, AlertDescription } from '@/components/ui/alert'
import {
  AlertDialog, AlertDialogAction, AlertDialogCancel, AlertDialogContent, AlertDialogDescription,
  AlertDialogFooter, AlertDialogHeader, AlertDialogTitle, AlertDialogTrigger,
} from '@/components/ui/alert-dialog'
import { Avatar, AvatarFallback } from '@/components/ui/avatar'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Dialog, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle } from '@/components/ui/dialog'
import { Input } from '@/components/ui/input'
import { Tabs, TabsList, TabsTrigger } from '@/components/ui/tabs'
import { cn } from '@/lib/utils'
import type { Distributionv1Platform } from './api/swagger/Api'
import { platformName, platforms } from './console'
import type { Project } from './console'

export function Brand() {
  return (
    <span className="inline-flex items-center gap-2.5">
      <span className="grid size-8 place-items-center rounded-lg bg-primary text-primary-foreground shadow-xs">
        <Package2 className="size-[17px]" aria-hidden="true" />
      </span>
      <span className="text-[17px] leading-none font-semibold tracking-[-0.04em]">APDS</span>
    </span>
  )
}

export function PlatformMark({ platform, size = 'default' }: { platform?: Distributionv1Platform; size?: 'sm' | 'default' | 'lg' }) {
  const Icon = platform === platforms.ios ? Apple : Smartphone
  const box = size === 'lg' ? 'size-12 rounded-xl' : size === 'sm' ? 'size-7 rounded-md' : 'size-9 rounded-lg'
  const iconClass = size === 'lg' ? 'size-5' : size === 'sm' ? 'size-3.5' : 'size-4'
  return (
    <Avatar className={cn('shrink-0 border bg-muted/60 after:hidden', box)} aria-hidden="true">
      <AvatarFallback className={cn('bg-transparent text-foreground/80', box)}>
        <Icon className={iconClass} />
      </AvatarFallback>
    </Avatar>
  )
}

export function AppIcon({
  iconUrl,
  platform,
  alt = '',
  size = 'default',
}: {
  iconUrl?: string
  platform?: Distributionv1Platform
  alt?: string
  size?: 'sm' | 'default' | 'lg'
}) {
  const [failed, setFailed] = useState(false)
  const box = size === 'lg' ? 'size-12 rounded-xl' : size === 'sm' ? 'size-7 rounded-md' : 'size-10 rounded-lg'
  if (!iconUrl || failed) {
    return <PlatformMark platform={platform} size={size} />
  }
  return (
    <img
      src={iconUrl}
      alt={alt}
      loading="lazy"
      onError={() => setFailed(true)}
      className={cn('shrink-0 border bg-muted object-cover shadow-2xs', box)}
    />
  )
}

export function AccessBadge({ protectedDownload }: { protectedDownload?: boolean }) {
  const Icon = protectedDownload ? LockKeyhole : Globe2
  return (
    <Badge
      variant={protectedDownload ? 'secondary' : 'outline'}
      className="gap-1 font-normal"
    >
      <Icon className="size-3" aria-hidden="true" />
      {protectedDownload ? '密码保护' : '公开'}
    </Badge>
  )
}

export function ProjectIdentity({ project }: { project: Project }) {
  return (
    <div className="flex min-w-0 items-center gap-3">
      <AppIcon iconUrl={project.latest_build?.icon_url} platform={project.platform} alt={project.name ?? ''} />
      <div className="min-w-0">
        <p className="text-sm leading-5 font-medium wrap-anywhere">{project.name}</p>
        <p className="truncate font-mono text-xs leading-5 text-muted-foreground">
          {platformName(project.platform)} · {project.bundle_id}
        </p>
      </div>
    </div>
  )
}

export function QRCodeBox({ value, size = 180, label = '扫码安装二维码' }: { value: string; size?: number; label?: string }) {
  const qr = useMemo(() => {
    if (!value) return null
    try {
      const encoded = encode(value, { ecc: 'L', border: 2 })
      let d = ''
      for (let y = 0; y < encoded.size; y++) {
        const row = encoded.data[y]
        for (let x = 0; x < encoded.size; x++) {
          if (row[x]) d += `M${x} ${y}h1v1h-1z`
        }
      }
      return { size: encoded.size, d }
    } catch {
      return null
    }
  }, [value])

  if (!qr) return null
  return (
    <div className="inline-flex rounded-xl border bg-white p-2.5 shadow-xs">
      <svg
        xmlns="http://www.w3.org/2000/svg"
        viewBox={`0 0 ${qr.size} ${qr.size}`}
        width={size}
        height={size}
        role="img"
        aria-label={label}
        shapeRendering="crispEdges"
      >
        <rect width="100%" height="100%" fill="#ffffff" />
        <path d={qr.d} fill="#09090b" />
      </svg>
    </div>
  )
}

export function ShareModal({
  title,
  projectUrl,
  buildUrl,
  defaultMode,
  passwordProtected,
  subtitle,
  close,
}: {
  title: string
  projectUrl?: string
  buildUrl?: string
  defaultMode?: 'project' | 'build'
  passwordProtected?: boolean
  subtitle?: string
  close: () => void
}) {
  const hasBoth = Boolean(projectUrl && buildUrl)
  const initialMode: 'project' | 'build' =
    defaultMode === 'project' && projectUrl ? 'project' :
    defaultMode === 'build' && buildUrl ? 'build' :
    buildUrl ? 'build' : 'project'
  const [mode, setMode] = useState<'project' | 'build'>(initialMode)
  const activeUrl = mode === 'project' ? (projectUrl || buildUrl || '') : (buildUrl || projectUrl || '')

  return (
    <Modal title={title} description={subtitle} close={close}>
      <div className="grid gap-4">
        {hasBoth ? (
          <Tabs value={mode} onValueChange={v => setMode(v === 'project' ? 'project' : 'build')}>
            <TabsList className="grid w-full grid-cols-2">
              <TabsTrigger value="build">当前版本直链</TabsTrigger>
              <TabsTrigger value="project">项目固定最新版</TabsTrigger>
            </TabsList>
          </Tabs>
        ) : null}
        <div className="flex flex-col items-center gap-3 rounded-xl border bg-muted/35 p-5 text-center">
          <QRCodeBox value={activeUrl} size={176} />
          <div className="space-y-1">
            <p className="flex items-center justify-center gap-1.5 text-sm font-medium">
              <QrCode className="size-3.5 text-muted-foreground" />
              {mode === 'project' ? '固定入口，始终指向最新构建' : '手机相机扫码即可打开安装页'}
            </p>
            {passwordProtected ? (
              <p className="text-xs text-muted-foreground">该项目已启用密码保护，下载前需输入项目密码。</p>
            ) : null}
          </div>
        </div>
        <CopyField label={mode === 'project' ? '项目固定链接' : '版本安装链接'} value={activeUrl} />
        <DialogFooter>
          <Button variant="outline" type="button" onClick={close}>关闭</Button>
          <Button asChild>
            <a href={activeUrl} target="_blank" rel="noreferrer">打开安装页<ArrowUpRight /></a>
          </Button>
        </DialogFooter>
      </div>
    </Modal>
  )
}

export function Modal({ title, description, children, close, busy = false, className }: {
  title: string
  description?: string
  children: ReactNode
  close: () => void
  busy?: boolean
  className?: string
}) {
  const trigger = useRef<HTMLElement>(null)
  useLayoutEffect(() => {
    if (document.activeElement instanceof HTMLElement) trigger.current = document.activeElement
  }, [])

  return (
    <Dialog open onOpenChange={open => { if (!open && !busy) close() }}>
      <DialogContent
        className={cn('max-h-[calc(100dvh-2rem)] overflow-y-auto', className)}
        showCloseButton={!busy}
        {...(!description ? { 'aria-describedby': undefined } : {})}
        onEscapeKeyDown={event => { if (busy) event.preventDefault() }}
        onInteractOutside={event => { if (busy) event.preventDefault() }}
        onCloseAutoFocus={event => {
          if (trigger.current?.isConnected) {
            event.preventDefault()
            trigger.current.focus()
          }
        }}
      >
        <DialogHeader>
          <DialogTitle>{title}</DialogTitle>
          {description ? <DialogDescription>{description}</DialogDescription> : null}
        </DialogHeader>
        {children}
      </DialogContent>
    </Dialog>
  )
}

export function ConfirmAction({
  label,
  title,
  description,
  disabled,
  variant = 'ghost',
  onConfirm,
}: {
  label: string
  title: string
  description: string
  disabled?: boolean
  variant?: 'ghost' | 'outline' | 'destructive'
  onConfirm: () => void
}) {
  return (
    <AlertDialog>
      <AlertDialogTrigger asChild>
        <Button
          type="button"
          variant={variant}
          size="sm"
          className={variant === 'destructive' ? undefined : 'text-destructive hover:text-destructive'}
          disabled={disabled}
        >
          {label}
        </Button>
      </AlertDialogTrigger>
      <AlertDialogContent>
        <AlertDialogHeader>
          <AlertDialogTitle>{title}</AlertDialogTitle>
          <AlertDialogDescription>{description}</AlertDialogDescription>
        </AlertDialogHeader>
        <AlertDialogFooter>
          <AlertDialogCancel>取消</AlertDialogCancel>
          <AlertDialogAction variant="destructive" onClick={onConfirm}>{label}</AlertDialogAction>
        </AlertDialogFooter>
      </AlertDialogContent>
    </AlertDialog>
  )
}

export function CopyField({ label, value }: { label: string; value: string }) {
  const [copied, setCopied] = useState(false)
  const [failed, setFailed] = useState(false)

  async function copy() {
    try {
      await navigator.clipboard.writeText(value)
      setFailed(false)
      setCopied(true)
      window.setTimeout(() => setCopied(false), 1800)
    } catch {
      setFailed(true)
    }
  }

  return (
    <div className="min-w-0 space-y-1.5">
      <div className="flex min-w-0 gap-2">
        <Input
          className="min-w-0 bg-muted/40 font-mono text-xs"
          aria-label={label}
          readOnly
          value={value}
          onFocus={event => event.currentTarget.select()}
        />
        <Button
          variant="outline"
          size="icon"
          type="button"
          aria-label={`复制${label}`}
          title={`复制${label}`}
          onClick={copy}
        >
          {copied ? <Check className="size-4 text-emerald-600 dark:text-emerald-400" /> : <Copy className="size-4" />}
        </Button>
      </div>
      {failed ? <p className="text-xs text-muted-foreground" role="status">请选中文本后手动复制。</p> : null}
    </div>
  )
}

export function CodeBlock({ label, code }: { label: string; code: string }) {
  const [copied, setCopied] = useState(false)
  async function copy() {
    try {
      await navigator.clipboard.writeText(code)
      setCopied(true)
      window.setTimeout(() => setCopied(false), 1800)
    } catch {
      // Ignore clipboard rejection.
    }
  }
  return (
    <div className="overflow-hidden rounded-lg border bg-muted/45">
      <div className="flex items-center justify-between border-b px-3 py-1.5 text-xs text-muted-foreground">
        <span className="font-medium">{label}</span>
        <Button type="button" variant="ghost" size="xs" className="h-6 gap-1 px-2 text-xs" onClick={copy}>
          {copied ? <Check className="size-3 text-emerald-600 dark:text-emerald-400" /> : <Copy className="size-3" />}
          {copied ? '已复制' : '复制'}
        </Button>
      </div>
      <pre className="overflow-x-auto p-3 font-mono text-xs leading-5 text-foreground">{code}</pre>
    </div>
  )
}

export function Pagination({
  page,
  pages,
  total,
  setPage,
}: {
  page: number
  pages: number
  total?: number
  setPage: (page: number) => void
}) {
  if (pages <= 1 && page === 0) return null
  return (
    <div className="flex items-center justify-between gap-4 border-t px-4 py-3 sm:px-6">
      <span className="text-xs text-muted-foreground tabular-nums sm:text-sm">
        第 {page + 1} / {Math.max(page + 1, pages)} 页{typeof total === 'number' ? ` · 共 ${total} 条` : ''}
      </span>
      <div className="flex gap-2">
        <Button type="button" variant="outline" size="icon-sm" aria-label="上一页" disabled={page === 0} onClick={() => setPage(page - 1)}>
          <ChevronLeft className="size-4" />
        </Button>
        <Button type="button" variant="outline" size="icon-sm" aria-label="下一页" disabled={page + 1 >= pages} onClick={() => setPage(page + 1)}>
          <ChevronRight className="size-4" />
        </Button>
      </div>
    </div>
  )
}

export function ErrorAlert({ message }: { message: string }) {
  return (
    <Alert variant="destructive">
      <CircleAlert />
      <AlertDescription className="wrap-anywhere">{message}</AlertDescription>
    </Alert>
  )
}

export function LoadingState({ label }: { label: string }) {
  return (
    <div role="status" className="flex items-center justify-center gap-2 px-4 py-12 text-sm text-muted-foreground">
      <Loader2 className="size-4 motion-safe:animate-spin" aria-hidden="true" />
      {label}
    </div>
  )
}
