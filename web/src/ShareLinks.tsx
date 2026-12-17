import { useMemo, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { ArrowUpRight, CheckCircle2, QrCode } from 'lucide-react'
import { encode } from 'uqr'
import { Button } from '@/components/ui/button'
import { DialogFooter } from '@/components/ui/dialog'
import { Tabs, TabsList, TabsTrigger } from '@/components/ui/tabs'
import { CopyField, ErrorAlert, Modal } from './ui'

export function QRCodeBox({ value, size = 180, label }: { value: string; size?: number; label?: string }) {
  const { t } = useTranslation()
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
    <div className="inline-flex rounded-xl border bg-qr-background p-2.5 shadow-xs">
      <svg
        xmlns="http://www.w3.org/2000/svg"
        viewBox={`0 0 ${qr.size} ${qr.size}`}
        width={size}
        height={size}
        role="img"
        aria-label={label ?? t('ui.qrLabel')}
        shapeRendering="crispEdges"
      >
        <rect width="100%" height="100%" className="fill-qr-background" />
        <path d={qr.d} className="fill-qr-foreground" />
      </svg>
    </div>
  )
}

type ShareLinksProps = {
  projectUrl?: string
  buildUrl?: string
  defaultMode?: 'project' | 'build'
  passwordProtected?: boolean
  close: () => void
}

export function ShareModal({ title, subtitle, ...props }: ShareLinksProps & { title: string; subtitle?: string }) {
  return (
    <Modal title={title} description={subtitle} close={props.close}>
      <ShareLinks {...props} />
    </Modal>
  )
}

export function ShareLinks({
  projectUrl, buildUrl, defaultMode, passwordProtected, close, publishedTitle, projectId,
}: ShareLinksProps & { publishedTitle?: string; projectId?: string }) {
  const { t } = useTranslation()
  const [mode, setMode] = useState(defaultMode ?? 'build')
  const showProject = !!projectUrl && (mode === 'project' || !buildUrl)
  const activeUrl = showProject ? projectUrl : buildUrl
  if (!activeUrl) return <ErrorAlert message={t('upload.noInstallUrl')} />

  return (
    <div className="grid min-w-0 gap-4">
      {projectUrl && buildUrl ? (
        <Tabs value={mode} onValueChange={v => setMode(v === 'project' ? 'project' : 'build')}>
          <TabsList aria-label={t('common.installLink')} className="grid w-full grid-cols-2">
            <TabsTrigger value="build">{t('ui.share.buildTab')}</TabsTrigger>
            <TabsTrigger value="project">{t('ui.share.projectTab')}</TabsTrigger>
          </TabsList>
        </Tabs>
      ) : null}
      <div className="flex flex-col items-center gap-3 rounded-xl border bg-muted/35 p-4 text-center">
        <QRCodeBox value={activeUrl} size={176} />
        <div className="flex flex-col gap-1 text-xs text-muted-foreground">
          {publishedTitle ? (
            <p className="flex items-center justify-center gap-1.5 text-sm font-medium text-foreground wrap-anywhere">
              <CheckCircle2 className="size-4 shrink-0 text-success" />{publishedTitle}
            </p>
          ) : null}
          <p className="flex items-center justify-center gap-1.5">
            <QrCode className="hidden size-3.5 shrink-0 sm:block" />
            {showProject ? t('ui.share.projectHint') : publishedTitle ? t('upload.shareHint') : t('ui.share.buildHint')}
          </p>
          {passwordProtected ? <p>{t('ui.share.passwordNote')}</p> : null}
        </div>
      </div>
      <CopyField key={activeUrl} label={showProject ? t('ui.share.projectLink') : t('ui.share.buildLink')} value={activeUrl} />
      <DialogFooter className="sm:flex-wrap">
        {projectId ? (
          <Button asChild variant="ghost" className="sm:mr-auto">
            <a href={`#projects/${projectId}`} onClick={close}>{t('quick.viewProject')}</a>
          </Button>
        ) : null}
        <Button type="button" variant={publishedTitle ? 'default' : 'outline'} onClick={close}>
          {publishedTitle ? t('common.done') : t('common.close')}
        </Button>
        <Button asChild variant={publishedTitle ? 'outline' : 'default'}>
          <a href={activeUrl} target="_blank" rel="noreferrer">{t('common.openInstallPage')}<ArrowUpRight data-icon="inline-end" /></a>
        </Button>
      </DialogFooter>
    </div>
  )
}
