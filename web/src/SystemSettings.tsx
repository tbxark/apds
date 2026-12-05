import { useEffect, useState } from 'react'
import type { ReactNode } from 'react'
import {
  Boxes, Download, HardDrive, Layers, Link2, Loader2, RefreshCw, Server, Trash2, UploadCloud,
} from 'lucide-react'
import { Button } from '@/components/ui/button'
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from '@/components/ui/card'
import { cn } from '@/lib/utils'
import type {
  Api, Distributionv1GetSystemOverviewResponse, Distributionv1GetSystemSettingsResponse,
} from './api/swagger/Api'
import { errorMessage, fileSize } from './console'
import { useToast } from './toast-context'
import { CopyField, ErrorAlert, LoadingState } from './ui'

export default function SystemSettings({ client, onSwept }: { client: Api<never>; onSwept?: () => void }) {
  const [settings, setSettings] = useState<Distributionv1GetSystemSettingsResponse>()
  const [overview, setOverview] = useState<Distributionv1GetSystemOverviewResponse>()
  const [error, setError] = useState('')
  const [busy, setBusy] = useState(true)
  const [sweeping, setSweeping] = useState(false)
  const [revision, setRevision] = useState(0)
  const { notify } = useToast()

  useEffect(() => {
    const controller = new AbortController()
    Promise.all([
      client.v1.systemSettingsList({ signal: controller.signal }),
      client.v1.systemOverviewList({ signal: controller.signal }),
    ]).then(([settingsRes, overviewRes]) => {
      if (!settingsRes.data.data) throw new Error('服务器未返回系统设置。')
      setSettings(settingsRes.data.data)
      setOverview(overviewRes.data.data)
    }).catch((err: unknown) => {
      if (!controller.signal.aborted) setError(errorMessage(err))
    }).finally(() => {
      if (!controller.signal.aborted) setBusy(false)
    })
    return () => controller.abort()
  }, [client, revision])

  function refresh() {
    setBusy(true)
    setError('')
    setRevision(value => value + 1)
  }

  async function triggerSweep() {
    setSweeping(true)
    setError('')
    try {
      const { data } = await client.v1.systemSweepCreate()
      const removedPending = data.data?.removed_pending_builds ?? 0
      const removedSessions = data.data?.removed_expired_sessions ?? 0
      notify(`清理完成：移除了 ${removedPending} 条过期上传与 ${removedSessions} 条过期会话`)
      refresh()
      onSwept?.()
    } catch (err) {
      setError(errorMessage(err))
    } finally {
      setSweeping(false)
    }
  }

  return (
    <div className="space-y-6">
      <div className="flex flex-wrap items-end justify-between gap-3">
        <div className="space-y-1">
          <h1 className="text-2xl leading-tight font-semibold tracking-tight sm:text-3xl">系统设置</h1>
          <p className="text-sm text-muted-foreground">查看服务运行状态与当前加载的部署配置（部署参数以服务端配置文件为准）。</p>
        </div>
        <div className="flex flex-wrap items-center gap-2">
          <Button variant="outline" type="button" disabled={sweeping || busy} onClick={triggerSweep}>
            {sweeping ? <Loader2 className="motion-safe:animate-spin" /> : <Trash2 />}
            {sweeping ? '正在清理…' : '立即清理过期上传'}
          </Button>
          <Button variant="outline" type="button" disabled={busy} onClick={refresh}>
            <RefreshCw className={cn(busy && 'motion-safe:animate-spin')} />
            {busy ? '正在读取…' : '刷新'}
          </Button>
        </div>
      </div>

      {error ? <ErrorAlert message={error} /> : null}
      {!settings && busy ? <Card><LoadingState label="正在加载系统设置…" /></Card> : null}

      {overview ? (
        <section aria-label="运行指标" className="grid gap-3 sm:grid-cols-2 lg:grid-cols-4">
          <MetricCard icon={<Layers className="size-4 text-muted-foreground" />} label="项目数量" value={String(overview.project_count ?? 0)} />
          <MetricCard
            icon={<Boxes className="size-4 text-muted-foreground" />}
            label="已发布 / 待确认构建"
            value={`${overview.ready_build_count ?? 0} / ${overview.pending_build_count ?? 0}`}
          />
          <MetricCard icon={<HardDrive className="size-4 text-muted-foreground" />} label="制品占用空间" value={fileSize(overview.total_file_size ?? 0)} />
          <MetricCard icon={<Download className="size-4 text-muted-foreground" />} label="累计安装下载" value={String(overview.total_downloads ?? 0)} />
        </section>
      ) : null}

      {settings ? (
        <div className="grid items-start gap-4 lg:grid-cols-2">
          <Card className="lg:col-span-2">
            <CardHeader>
              <CardTitle role="heading" aria-level={2} className="flex items-center gap-2">
                <Link2 className="size-4 text-muted-foreground" />分发地址
              </CardTitle>
              <CardDescription>供安装链接、CLI 与制品传输使用。</CardDescription>
            </CardHeader>
            <CardContent>
              <dl className="divide-y">
                <Setting label="公开安装地址"><CopyField label="公开安装地址" value={settings.public_base_url ?? ''} /></Setting>
                <Setting label="上传地址"><CopyField label="上传地址" value={settings.upload_base_url ?? ''} /></Setting>
                <Setting label="文件下载地址"><CopyField label="文件下载地址" value={settings.download_base_url ?? ''} /></Setting>
              </dl>
            </CardContent>
          </Card>

          <Card>
            <CardHeader>
              <CardTitle role="heading" aria-level={2} className="flex items-center gap-2">
                <UploadCloud className="size-4 text-muted-foreground" />上传与清理策略
              </CardTitle>
            </CardHeader>
            <CardContent>
              <dl className="divide-y">
                <Setting label="单次上传上限">{settings.max_upload_bytes ? fileSize(settings.max_upload_bytes) : '—'}</Setting>
                <Setting label="上传授权有效期">{duration(settings.upload_grant_seconds)}</Setting>
                <Setting label="过期构建自动清理">{settings.pending_cleanup_enabled ? '已启用' : '已关闭'}</Setting>
                {settings.pending_cleanup_enabled ? (
                  <>
                    <Setting label="清理频率">{duration(settings.pending_cleanup_interval_seconds)}</Setting>
                    <Setting label="待确认保留时长">{duration(settings.pending_upload_ttl_seconds)}</Setting>
                  </>
                ) : null}
              </dl>
            </CardContent>
          </Card>

          <Card>
            <CardHeader>
              <CardTitle role="heading" aria-level={2} className="flex items-center gap-2">
                <Server className="size-4 text-muted-foreground" />服务信息
              </CardTitle>
            </CardHeader>
            <CardContent>
              <dl className="divide-y">
                <Setting label="管理员账号">{settings.administrator}</Setting>
                <Setting label="安装页品牌名">{settings.install_page_title}</Setting>
                <Setting label="服务构建版本"><code className="font-mono text-xs wrap-anywhere">{settings.version}</code></Setting>
              </dl>
            </CardContent>
          </Card>
        </div>
      ) : null}
    </div>
  )
}

function MetricCard({ icon, label, value }: { icon: ReactNode; label: string; value: string }) {
  return (
    <Card className="py-4">
      <CardContent className="space-y-1 px-4">
        <div className="flex items-center justify-between text-xs text-muted-foreground">
          <span>{label}</span>
          {icon}
        </div>
        <p className="text-xl font-semibold tracking-tight tabular-nums">{value}</p>
      </CardContent>
    </Card>
  )
}

function Setting({ label, children }: { label: string; children: ReactNode }) {
  return (
    <div className="grid items-center gap-2 py-3 first:pt-0 last:pb-0 sm:grid-cols-[minmax(8rem,1fr)_minmax(0,3fr)] sm:gap-4">
      <dt className="text-sm text-muted-foreground">{label}</dt>
      <dd className="min-w-0 text-sm wrap-anywhere">{children}</dd>
    </div>
  )
}

function duration(seconds?: number) {
  if (!seconds) return '—'
  if (seconds % 3600 === 0) return `${seconds / 3600} 小时`
  if (seconds % 60 === 0) return `${seconds / 60} 分钟`
  return `${seconds} 秒`
}
