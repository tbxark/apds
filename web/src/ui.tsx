import { useEffect, useLayoutEffect, useRef, useState } from 'react'
import type { ReactNode } from 'react'
import {
  Apple, Check, ChevronLeft, ChevronRight, CircleAlert, Copy,
  Globe2, Languages, Loader2, LockKeyhole, Smartphone,
} from 'lucide-react'
import type { LucideIcon } from 'lucide-react'
import { useTranslation } from 'react-i18next'
import { Alert, AlertDescription } from '@/components/ui/alert'
import {
  AlertDialog, AlertDialogAction, AlertDialogCancel, AlertDialogContent, AlertDialogDescription,
  AlertDialogFooter, AlertDialogHeader, AlertDialogTitle, AlertDialogTrigger,
} from '@/components/ui/alert-dialog'
import { Avatar, AvatarFallback } from '@/components/ui/avatar'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Dialog, DialogContent, DialogDescription, DialogHeader, DialogTitle } from '@/components/ui/dialog'
import {
  DropdownMenu, DropdownMenuContent, DropdownMenuRadioGroup, DropdownMenuRadioItem, DropdownMenuTrigger,
} from '@/components/ui/dropdown-menu'
import { Empty, EmptyDescription, EmptyHeader, EmptyMedia, EmptyTitle } from '@/components/ui/empty'
import { Input } from '@/components/ui/input'
import { cn } from '@/lib/utils'
import type { Distributionv1Platform } from './api/swagger/Api'
import { languages } from './i18n'
import type { Language } from './i18n'
import { fileSize, platformName, platforms } from './console'
import type { Project, UploadProgress } from './console'

export function Brand() {
  return (
    <span className="inline-flex items-center gap-2.5">
      <img src="/assets/apds.svg" width="32" height="32" alt="" />
      <span className="text-lg leading-none font-bold tracking-[-0.04em]">APDS</span>
    </span>
  )
}

export function GitHubMark({ className }: { className?: string }) {
  return (
    <svg viewBox="0 0 16 16" fill="currentColor" aria-hidden="true" className={className}>
      <path d="M8 0C3.58 0 0 3.58 0 8c0 3.54 2.29 6.53 5.47 7.59.4.07.55-.17.55-.38 0-.19-.01-.82-.01-1.49-2.01.37-2.53-.49-2.69-.94-.09-.23-.48-.94-.82-1.13-.28-.15-.68-.52-.01-.53.63-.01 1.08.58 1.23.82.72 1.21 1.87.87 2.33.66.07-.52.28-.87.51-1.07-1.78-.2-3.64-.89-3.64-3.95 0-.87.31-1.59.82-2.15-.08-.2-.36-1.02.08-2.12 0 0 .67-.21 2.2.82a7.6 7.6 0 0 1 4 0c1.53-1.04 2.2-.82 2.2-.82.44 1.1.16 1.92.08 2.12.51.56.82 1.27.82 2.15 0 3.07-1.87 3.75-3.65 3.95.29.25.54.73.54 1.48 0 1.07-.01 1.93-.01 2.2 0 .21.15.46.55.38A8.01 8.01 0 0 0 16 8c0-4.42-3.58-8-8-8Z" />
    </svg>
  )
}

export function Footer() {
  return (
    <footer className="py-6 text-center text-xs text-muted-foreground">
      <a
        className="inline-flex items-center gap-1.5 rounded-sm hover:text-foreground focus-visible:ring-3 focus-visible:ring-ring/50 focus-visible:outline-none"
        href="https://github.com/tbxark/apds"
        target="_blank"
        rel="noopener noreferrer"
      >
        <GitHubMark className="size-3.5" />
        tbxark/apds
      </a>
    </footer>
  )
}

type Metric = {
  icon: LucideIcon
  label: string
  value: string | number
  hint?: string
}

export function Metrics({ label, items, loading = false }: { label: string; items: Metric[]; loading?: boolean }) {
  return (
    <dl aria-label={label} aria-busy={loading} className="grid grid-cols-2 gap-px overflow-hidden rounded-xl bg-border shadow-xs ring-1 ring-border md:grid-cols-4">
      {items.map(({ icon: Icon, label, value, hint }) => (
        <div key={label} className="flex min-w-0 flex-col gap-1.5 bg-card p-3 sm:px-5 sm:py-4">
          <dt className="flex items-center gap-2 text-xs font-medium text-muted-foreground sm:text-sm">
            <Icon className="size-4 shrink-0 text-primary" aria-hidden="true" />
            {label}
          </dt>
          <dd className="mt-auto text-xl leading-tight font-semibold tracking-tight tabular-nums wrap-anywhere sm:text-2xl">{value}</dd>
          {hint ? <dd className="text-xs text-muted-foreground">{hint}</dd> : null}
        </div>
      ))}
    </dl>
  )
}

export function PlatformMark({ platform, size = 'default' }: { platform?: Distributionv1Platform; size?: 'sm' | 'default' | 'lg' }) {
  const Icon = platform === platforms.ios ? Apple : Smartphone
  const box = size === 'lg' ? 'size-14 rounded-2xl' : size === 'sm' ? 'size-7 rounded-md' : 'size-10 rounded-lg'
  const iconClass = size === 'lg' ? 'size-6' : size === 'sm' ? 'size-3.5' : 'size-4'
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
  const box = size === 'lg' ? 'size-14 rounded-2xl' : size === 'sm' ? 'size-7 rounded-md' : 'size-10 rounded-lg'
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
  const { t } = useTranslation()
  const Icon = protectedDownload ? LockKeyhole : Globe2
  return (
    <Badge
      variant={protectedDownload ? 'outline' : 'secondary'}
      className="gap-1 font-normal"
    >
      <Icon className="size-3" aria-hidden="true" />
      {protectedDownload ? t('ui.protected') : t('ui.public')}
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

export function UploadStatus({ stage, progress }: { stage: string; progress?: UploadProgress }) {
  return (
    <div className="flex flex-col gap-2 rounded-lg border bg-muted/35 p-3">
      <div className="flex flex-wrap items-center justify-between gap-2 text-xs">
        <span role="status" className="flex items-center gap-1.5 font-medium">
          <Loader2 className="size-3.5 motion-safe:animate-spin" />{stage}
        </span>
        {progress ? (
          <span className="font-mono text-muted-foreground tabular-nums">
            {progress.percent}% · {fileSize(progress.loaded)} / {fileSize(progress.total)}
            {progress.bytesPerSecond > 0 ? ` (${fileSize(progress.bytesPerSecond)}/s)` : ''}
          </span>
        ) : null}
      </div>
      <div role="progressbar" aria-label={stage} aria-valuenow={progress?.percent} className="h-1.5 overflow-hidden rounded-full bg-muted">
        <div
          className={cn('h-full bg-primary transition-transform', progress ? 'origin-left' : 'motion-safe:animate-pulse')}
          style={progress ? { transform: `scaleX(${progress.percent / 100})` } : undefined}
        />
      </div>
    </div>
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
        className={cn('max-h-[calc(100dvh-2rem)] grid-cols-[minmax(0,1fr)] overflow-y-auto max-sm:gap-4 max-sm:p-4', className)}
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
        <DialogHeader className="pr-8 wrap-anywhere">
          <DialogTitle className="leading-snug wrap-anywhere">{title}</DialogTitle>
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
  compactIcon: CompactIcon,
  onConfirm,
}: {
  label: string
  title: string
  description: string
  disabled?: boolean
  variant?: 'ghost' | 'outline' | 'destructive'
  compactIcon?: LucideIcon
  onConfirm: () => void
}) {
  const { t } = useTranslation()
  return (
    <AlertDialog>
      <AlertDialogTrigger asChild>
        <Button
          type="button"
          variant={variant}
          size="sm"
          title={CompactIcon ? label : undefined}
          className={cn(
            variant !== 'destructive' && 'text-destructive hover:text-destructive',
            CompactIcon && 'max-lg:size-8 max-lg:p-0',
          )}
          disabled={disabled}
        >
          {CompactIcon ? <CompactIcon className="lg:hidden" /> : null}
          <span className={CompactIcon && 'max-lg:sr-only'}>{label}</span>
        </Button>
      </AlertDialogTrigger>
      <AlertDialogContent>
        <AlertDialogHeader>
          <AlertDialogTitle>{title}</AlertDialogTitle>
          <AlertDialogDescription>{description}</AlertDialogDescription>
        </AlertDialogHeader>
        <AlertDialogFooter>
          <AlertDialogCancel>{t('common.cancel')}</AlertDialogCancel>
          <AlertDialogAction variant="destructive" onClick={onConfirm}>{label}</AlertDialogAction>
        </AlertDialogFooter>
      </AlertDialogContent>
    </AlertDialog>
  )
}

function useCopy(value: string) {
  const [status, setStatus] = useState<'idle' | 'copied' | 'failed'>('idle')
  const timer = useRef<number>(undefined)
  useEffect(() => () => window.clearTimeout(timer.current), [])

  async function copy() {
    try {
      await navigator.clipboard.writeText(value)
      window.clearTimeout(timer.current)
      setStatus('copied')
      timer.current = window.setTimeout(() => setStatus('idle'), 1800)
    } catch {
      setStatus('failed')
    }
  }

  return { copy, copied: status === 'copied', failed: status === 'failed' }
}

export function CopyField({ label, value }: { label: string; value: string }) {
  const { t } = useTranslation()
  const { copy, copied, failed } = useCopy(value)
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
          aria-label={t('ui.copyLabel', { label })}
          title={t('ui.copyLabel', { label })}
          onClick={copy}
        >
          {copied ? <Check className="size-4 text-success" /> : <Copy className="size-4" />}
        </Button>
      </div>
      {failed ? <p className="text-xs text-muted-foreground" role="status">{t('ui.copyManually')}</p> : null}
    </div>
  )
}

export function CodeBlock({ label, code }: { label: string; code: string }) {
  const { t } = useTranslation()
  const { copy, copied, failed } = useCopy(code)
  return (
    <div className="overflow-hidden rounded-lg border bg-muted/45">
      <div className="flex items-center justify-between border-b px-3 py-1.5 text-xs text-muted-foreground">
        <span className="font-medium">{label}</span>
        <Button type="button" variant="ghost" size="xs" className="h-6 gap-1 px-2 text-xs" onClick={copy}>
          {copied ? <Check className="size-3 text-success" /> : <Copy className="size-3" />}
          {copied ? t('common.copied') : t('common.copy')}
        </Button>
      </div>
      <pre className="overflow-x-auto p-3 font-mono text-xs leading-5 text-foreground">{code}</pre>
      {failed ? <p className="px-3 pb-3 text-xs text-muted-foreground" role="status">{t('ui.copyManually')}</p> : null}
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
  const { t } = useTranslation()
  if (pages <= 1 && page === 0) return null
  return (
    <div className="flex items-center justify-between gap-4 border-t px-4 py-3 sm:px-6">
      <span className="text-xs text-muted-foreground tabular-nums sm:text-sm">
        {t('ui.pagination.page', { page: page + 1, pages: Math.max(page + 1, pages) })}{typeof total === 'number' ? ` · ${t('ui.pagination.total', { total })}` : ''}
      </span>
      <div className="flex gap-2">
        <Button type="button" variant="outline" size="icon-sm" aria-label={t('ui.pagination.prev')} disabled={page === 0} onClick={() => setPage(page - 1)}>
          <ChevronLeft className="size-4" />
        </Button>
        <Button type="button" variant="outline" size="icon-sm" aria-label={t('ui.pagination.next')} disabled={page + 1 >= pages} onClick={() => setPage(page + 1)}>
          <ChevronRight className="size-4" />
        </Button>
      </div>
    </div>
  )
}

export function ListState({ loading, error, retry, loadingLabel, icon: Icon, title, description }: {
  loading: boolean
  error?: string
  retry: () => void
  loadingLabel: string
  icon: LucideIcon
  title: string
  description: string
}) {
  if (error) return <div className="px-(--card-spacing) pb-4"><ErrorAlert message={error} retry={retry} /></div>
  if (loading) return <LoadingState label={loadingLabel} />
  return (
    <Empty className="rounded-none border-t" role="status">
      <EmptyHeader>
        <EmptyMedia variant="icon"><Icon /></EmptyMedia>
        <EmptyTitle>{title}</EmptyTitle>
        <EmptyDescription>{description}</EmptyDescription>
      </EmptyHeader>
    </Empty>
  )
}

export function ErrorAlert({ message, retry }: { message: string; retry?: () => void }) {
  const { t } = useTranslation()
  return (
    <Alert variant="destructive">
      <CircleAlert />
      <AlertDescription className="flex flex-wrap items-center justify-between gap-2 wrap-anywhere">
        {message}
        {retry ? <Button type="button" variant="outline" size="sm" onClick={retry}>{t('common.retry')}</Button> : null}
      </AlertDescription>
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

export function LanguageSwitch() {
  const { t, i18n } = useTranslation()
  const current: Language = i18n.resolvedLanguage === 'zh' ? 'zh' : 'en'
  return (
    <DropdownMenu>
      <DropdownMenuTrigger asChild>
        <Button
          variant="ghost"
          size="sm"
          type="button"
          className="px-2 text-muted-foreground hover:text-foreground sm:px-3"
          aria-label={t('language.label')}
          title={t('language.label')}
        >
          <Languages className="size-4" />
          <span className="hidden sm:inline">{languages[current]}</span>
        </Button>
      </DropdownMenuTrigger>
      <DropdownMenuContent>
        <DropdownMenuRadioGroup value={current} onValueChange={value => void i18n.changeLanguage(value)}>
          {(Object.keys(languages) as Language[]).map(code => (
            <DropdownMenuRadioItem key={code} value={code} lang={code}>{languages[code]}</DropdownMenuRadioItem>
          ))}
        </DropdownMenuRadioGroup>
      </DropdownMenuContent>
    </DropdownMenu>
  )
}
