import { useEffect, useMemo, useRef, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Check, Copy } from 'lucide-react'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import type { Distributionv1ProvisionProfile } from './api/swagger/Api'
import { formatDate } from './console'

export function ProvisionTypeLabel({ type }: { type?: string }) {
  const { t } = useTranslation()
  switch (type) {
    case 'ad-hoc': return t('provision.types.adHoc')
    case 'development': return t('provision.types.development')
    case 'enterprise': return t('provision.types.enterprise')
    case 'app-store': return t('provision.types.appStore')
    default: return type || '—'
  }
}

function useCopyAll(value: string) {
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

export function ProvisionPanel({ provision }: { provision: Distributionv1ProvisionProfile }) {
  const { t } = useTranslation()
  const devices = useMemo(() => provision.devices ?? [], [provision.devices])
  const [query, setQuery] = useState('')
  const { copy, copied, failed } = useCopyAll(devices.join('\n'))
  const needle = query.trim().toLowerCase()
  const visible = useMemo(
    () => (needle ? devices.filter(id => id.toLowerCase().includes(needle)) : devices),
    [devices, needle],
  )

  return (
    <section className="grid gap-3 rounded-xl border bg-muted/30 p-3.5 text-xs" aria-label={t('provision.title')}>
      <div className="flex flex-wrap items-center justify-between gap-2">
        <h3 className="text-sm font-medium">{t('provision.title')}</h3>
        <Badge variant="outline" className="bg-background text-[11px] font-normal">
          <ProvisionTypeLabel type={provision.type} />
        </Badge>
      </div>
      <dl className="grid grid-cols-2 gap-3">
        <div>
          <dt className="text-muted-foreground">{t('provision.name')}</dt>
          <dd className="mt-0.5 text-foreground wrap-anywhere">{provision.name || '—'}</dd>
        </div>
        <div>
          <dt className="text-muted-foreground">{t('provision.team')}</dt>
          <dd className="mt-0.5 text-foreground wrap-anywhere">{provision.team_name || '—'}</dd>
        </div>
        <div>
          <dt className="text-muted-foreground">{t('provision.expires')}</dt>
          <dd className="mt-0.5 text-foreground tabular-nums">{formatDate(provision.expires_at?.seconds)}</dd>
        </div>
        <div>
          <dt className="text-muted-foreground">{t('provision.deviceCount')}</dt>
          <dd className="mt-0.5 text-foreground tabular-nums">{devices.length}</dd>
        </div>
      </dl>
      {devices.length > 0 ? (
        <div className="grid gap-2">
          <div className="flex gap-2">
            <Input
              className="min-w-0 bg-background text-xs"
              aria-label={t('provision.search')}
              placeholder={t('provision.search')}
              value={query}
              onChange={event => setQuery(event.target.value)}
            />
            <Button variant="outline" size="sm" type="button" onClick={copy}>
              {copied ? <Check className="text-success" /> : <Copy />}
              {t('provision.copyAll')}
            </Button>
          </div>
          {failed ? <p className="text-muted-foreground" role="status">{t('ui.copyManually')}</p> : null}
          <ul className="max-h-48 overflow-y-auto rounded-lg border bg-background p-1 font-mono">
            {visible.map(id => (
              <li key={id} className="px-2 py-1 break-all select-all">{id}</li>
            ))}
            {visible.length === 0 ? (
              <li className="px-2 py-1 font-sans text-muted-foreground">{t('provision.noMatch')}</li>
            ) : null}
          </ul>
        </div>
      ) : (
        <p className="text-muted-foreground">{t('provision.noDevices')}</p>
      )}
    </section>
  )
}
