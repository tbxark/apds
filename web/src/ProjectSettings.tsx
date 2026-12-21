import { Trans, useTranslation } from 'react-i18next'
import { useState } from 'react'
import type { FormEvent } from 'react'
import { CheckCircle2, Loader2, Send, Settings2, ShieldCheck, Trash2, Webhook } from 'lucide-react'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from '@/components/ui/card'
import { Input } from '@/components/ui/input'
import { InputGroup, InputGroupAddon, InputGroupInput } from '@/components/ui/input-group'
import { Label } from '@/components/ui/label'
import { RadioGroup, RadioGroupItem } from '@/components/ui/radio-group'
import { Textarea } from '@/components/ui/textarea'
import { Select, SelectContent, SelectGroup, SelectItem, SelectTrigger, SelectValue } from '@/components/ui/select'
import {
  AlertDialog,
  AlertDialogAction,
  AlertDialogCancel,
  AlertDialogContent,
  AlertDialogDescription,
  AlertDialogFooter,
  AlertDialogHeader,
  AlertDialogTitle,
} from '@/components/ui/alert-dialog'
import type { Distributionv1TestProjectWebhookResponse } from './api/swagger/Api'
import { errorMessage, maxKeepLatest, passwordMaxLength, passwordMinLength } from './console'
import { useToast } from './toast-context'
import { ConfirmAction, ErrorAlert } from './ui'
import type { DetailProps } from './projectTypes'

export function ProjectSettings({
  project,
  client,
  onChanged,
  onDeleted,
  onRefreshProjects,
}: Omit<DetailProps, 'tab'>) {
  const { t } = useTranslation()
  const { notify } = useToast()

  // General + retention + webhook state
  const [name, setName] = useState(project.name ?? '')
  const [description, setDescription] = useState(project.description ?? '')
  const [slug, setSlug] = useState(project.slug ?? '')
  const [maxBuilds, setMaxBuilds] = useState(String(project.max_builds ?? 0))
  const [webhookUrl, setWebhookUrl] = useState(project.webhook_url ?? '')
  const [webhookFormat, setWebhookFormat] = useState<WebhookFormat>(asWebhookFormat(project.webhook_format))
  const [webhookSecret, setWebhookSecret] = useState('')
  const [clearSecret, setClearSecret] = useState(false)
  const [savingMeta, setSavingMeta] = useState(false)
  const [metaError, setMetaError] = useState('')
  // Number of ready builds the pending save would delete; 0 when no confirmation is open.
  const [pruneCount, setPruneCount] = useState(0)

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

  function parsedMaxBuilds() {
    const parsed = Number.parseInt(maxBuilds.trim() || '0', 10)
    return Number.isFinite(parsed) && parsed > 0 ? parsed : 0
  }

  function submitGeneralAndWebhook(event: FormEvent<HTMLFormElement>) {
    event.preventDefault()
    const limit = parsedMaxBuilds()
    const ready = project.build_count ?? 0
    // Saving a lower limit deletes the oldest builds at once, so ask first.
    if (limit > 0 && ready > limit) {
      setPruneCount(ready - limit)
      return
    }
    void saveGeneralAndWebhook()
  }

  async function saveGeneralAndWebhook() {
    setPruneCount(0)
    setSavingMeta(true)
    setMetaError('')
    try {
      const { data } = await client.v1.projectsUpdate(project.id, {
        name: name.trim(),
        description: description.trim(),
        slug: slug.trim().toLowerCase(),
        max_builds: parsedMaxBuilds(),
        webhook_url: webhookUrl.trim(),
        webhook_secret: webhookSecret,
        clear_webhook_secret: clearSecret,
        webhook_format: webhookFormat,
      })
      const updated = data.data?.project
      if (!updated) throw new Error(t('psettings.noUpdated'))
      onChanged({ ...updated, id: project.id })
      setWebhookSecret('')
      setClearSecret(false)
      onRefreshProjects()
      notify(t('psettings.saved'))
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
        webhook_format: webhookFormat,
      })
      if (data.data) {
        setWebhookResult(data.data)
        notify(t('psettings.webhookOk', { status: data.data.status_code }))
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
      if (!updated) throw new Error(t('psettings.noUpdated'))
      onChanged({ ...updated, id: project.id })
      form.reset()
      notify(t('psettings.accessUpdated'))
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
      notify(t('psettings.deleted', { name: project.name }))
      onDeleted()
    } catch (err) {
      setDeleteError(errorMessage(err))
    } finally {
      setDeleting(false)
    }
  }

  return (
    <div className="grid items-start gap-5 lg:grid-cols-[minmax(0,1fr)_minmax(21rem,34%)]">
      <form className="min-w-0" onSubmit={submitGeneralAndWebhook}>
        <Card>
          <CardHeader>
            <CardTitle role="heading" aria-level={2} className="flex items-center gap-2">
              <Settings2 className="size-4 text-primary" />{t('psettings.basics')}
            </CardTitle>
          </CardHeader>
          <CardContent className="grid grid-cols-1 gap-4">
            <div className="grid items-start gap-4 sm:grid-cols-2">
              <div className="grid gap-2">
                <Label htmlFor="edit-project-name">{t('form.projectName')}</Label>
                <Input id="edit-project-name" value={name} onChange={e => setName(e.target.value)} maxLength={100} required />
              </div>
              <div className="grid gap-2">
                <Label htmlFor="edit-project-slug">{t('psettings.slug')}</Label>
                <InputGroup>
                  <InputGroupAddon className="font-mono">/p/</InputGroupAddon>
                  <InputGroupInput
                    id="edit-project-slug"
                    value={slug}
                    onChange={e => setSlug(e.target.value.toLowerCase())}
                    pattern="[a-z0-9]([a-z0-9\-]{0,62}[a-z0-9])?"
                    maxLength={64}
                    required
                    className="font-mono"
                    aria-describedby="slug-hint"
                  />
                </InputGroup>
                <p id="slug-hint" className="text-xs leading-5 text-muted-foreground">{t('psettings.slugHint')}</p>
              </div>
            </div>
            <div className="grid gap-2">
              <Label htmlFor="edit-project-desc">{t('form.description')}</Label>
              <Textarea
                id="edit-project-desc"
                rows={2}
                maxLength={500}
                value={description}
                onChange={e => setDescription(e.target.value)}
                placeholder={t('psettings.descPlaceholder')}
              />
            </div>
            <div className="flex flex-col gap-3 border-t pt-4 sm:flex-row sm:items-center sm:justify-between">
              <div className="flex flex-col gap-1.5">
                <Label htmlFor="edit-max-builds">{t('psettings.maxBuilds')}</Label>
                <p id="retention-hint" className="text-xs leading-5 text-muted-foreground">{t('psettings.maxBuildsHint')}</p>
              </div>
              <Input
                id="edit-max-builds"
                aria-describedby="retention-hint"
                type="number"
                min={0}
                max={maxKeepLatest}
                value={maxBuilds}
                onChange={e => setMaxBuilds(e.target.value)}
                className="sm:w-24 sm:shrink-0"
              />
            </div>
          </CardContent>
          <CardHeader className="rounded-none border-t pt-5">
            <CardTitle role="heading" aria-level={2} className="flex items-center gap-2">
              <Webhook className="size-4 text-primary" />{t('psettings.webhook.title')}
            </CardTitle>
            <CardDescription>
              <Trans i18nKey="psettings.webhook.desc" components={{ code: <code className="font-mono text-xs" /> }} />
            </CardDescription>
          </CardHeader>
          <CardContent className="grid grid-cols-1 gap-4">
            <div className="grid gap-2">
              <Label htmlFor="webhook-format">{t('psettings.webhook.format')}</Label>
              <Select value={webhookFormat} onValueChange={value => setWebhookFormat(asWebhookFormat(value))}>
                <SelectTrigger id="webhook-format" className="w-full sm:w-64"><SelectValue /></SelectTrigger>
                <SelectContent>
                  <SelectGroup>
                    {webhookFormats.map(format => (
                      <SelectItem key={format} value={format}>{t(`psettings.webhook.formats.${format}`)}</SelectItem>
                    ))}
                  </SelectGroup>
                </SelectContent>
              </Select>
              <p className="text-xs leading-5 text-muted-foreground">
                {webhookFormat === 'json' ? t('psettings.webhook.formatHintJson') : t('psettings.webhook.formatHintChat')}
              </p>
            </div>
            <div className="grid gap-2">
              <Label htmlFor="webhook-url">{t('psettings.webhook.url')}</Label>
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
                <Label htmlFor="webhook-secret">{t('psettings.webhook.secret')}</Label>
                {project.webhook_secret_configured ? (
                  <Badge variant="secondary" className="font-normal">{t('psettings.webhook.secretConfigured')}</Badge>
                ) : null}
              </div>
              <Input
                id="webhook-secret"
                type="password"
                autoComplete="new-password"
                value={webhookSecret}
                disabled={clearSecret}
                onChange={e => setWebhookSecret(e.target.value)}
                placeholder={project.webhook_secret_configured
                  ? t('psettings.webhook.secretKeep')
                  : webhookFormat === 'json' ? t('psettings.webhook.secretNew') : t('psettings.webhook.secretNewChat')}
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
                  {t('psettings.webhook.clearSecret')}
                </label>
              ) : null}
              {clearSecret ? <p className="text-xs text-muted-foreground">{t('psettings.webhook.testClearHint')}</p> : null}
            </div>

            {webhookResult ? (
              <div className="min-w-0 rounded-lg border bg-muted/35 p-3 text-xs">
                <p className="flex items-center gap-1.5 font-medium text-primary">
                  <CheckCircle2 className="size-3.5" />
                  {t('psettings.webhook.testOk', { status: webhookResult.status_code, ms: webhookResult.duration_ms ?? 0 })}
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

            <div className="flex flex-col gap-2 border-t pt-4 sm:flex-row sm:justify-between">
              <Button type="submit" className="h-auto min-h-9 whitespace-normal" disabled={savingMeta}>
                {savingMeta ? <Loader2 className="motion-safe:animate-spin" /> : null}
                {savingMeta ? t('psettings.saveMeta') : t('psettings.saveMetaBtn')}
              </Button>
              <Button
                type="button"
                variant="outline"
                disabled={testingWebhook || clearSecret || !webhookUrl.trim()}
                onClick={testWebhook}
              >
                {testingWebhook ? <Loader2 className="motion-safe:animate-spin" /> : <Send />}
                {testingWebhook ? t('psettings.sending') : t('psettings.sendTest')}
              </Button>
            </div>
          </CardContent>
        </Card>
      </form>

      <AlertDialog open={pruneCount > 0} onOpenChange={open => !open && setPruneCount(0)}>
        <AlertDialogContent>
          <AlertDialogHeader>
            <AlertDialogTitle>{t('psettings.pruneTitle', { count: pruneCount })}</AlertDialogTitle>
            <AlertDialogDescription>{t('psettings.pruneDesc', { limit: parsedMaxBuilds() })}</AlertDialogDescription>
          </AlertDialogHeader>
          <AlertDialogFooter>
            <AlertDialogCancel>{t('common.cancel')}</AlertDialogCancel>
            <AlertDialogAction variant="destructive" onClick={() => void saveGeneralAndWebhook()}>
              {t('psettings.pruneConfirm')}
            </AlertDialogAction>
          </AlertDialogFooter>
        </AlertDialogContent>
      </AlertDialog>

      <div className="flex min-w-0 flex-col gap-5">
        <Card>
          <CardHeader>
            <CardTitle role="heading" aria-level={2} className="flex items-center gap-2">
              <ShieldCheck className="size-4 text-primary" />{t('psettings.access.title')}
            </CardTitle>
            <CardDescription>{t('psettings.access.desc')}</CardDescription>
          </CardHeader>
          <CardContent>
            <form className="grid gap-4" onSubmit={saveAccess}>
              <fieldset className="grid gap-2">
                <legend className="mb-2 text-sm font-medium">{t('psettings.access.method')}</legend>
                <RadioGroup
                  name="download-access"
                  value={locked ? 'protected' : 'public'}
                  onValueChange={value => setLocked(value === 'protected')}
                  className="gap-2 sm:grid-cols-2 lg:grid-cols-1"
                >
                  <Label className="flex cursor-pointer items-start gap-3 rounded-lg border p-3 has-data-[state=checked]:border-primary/55 has-data-[state=checked]:bg-secondary/50">
                    <RadioGroupItem className="mt-0.5" value="public" />
                    <span className="grid gap-1">
                      <span className="font-medium">{t('psettings.access.public')}</span>
                      <span className="text-xs leading-5 font-normal text-muted-foreground">{t('psettings.access.publicHint')}</span>
                    </span>
                  </Label>
                  <Label className="flex cursor-pointer items-start gap-3 rounded-lg border p-3 has-data-[state=checked]:border-primary/55 has-data-[state=checked]:bg-secondary/50">
                    <RadioGroupItem className="mt-0.5" value="protected" />
                    <span className="grid gap-1">
                      <span className="font-medium">{t('ui.protected')}</span>
                      <span className="text-xs leading-5 font-normal text-muted-foreground">{t('psettings.access.protectedHint')}</span>
                    </span>
                  </Label>
                </RadioGroup>
              </fieldset>
              {locked ? (
                <div className="grid gap-2 sm:max-w-sm">
                  <Label htmlFor="download-password">{project.password_protected ? t('psettings.access.newPassword') : t('form.password')}</Label>
                  <Input id="download-password" name="password" type="password" autoComplete="new-password" required minLength={passwordMinLength} maxLength={passwordMaxLength} placeholder={t('form.passwordPlaceholder')} />
                </div>
              ) : null}
              {accessError ? <ErrorAlert message={accessError} /> : null}
              <Button type="submit" className="w-full" disabled={savingAccess || (!locked && !project.password_protected)}>
                {savingAccess ? t('psettings.saveMeta') : t('psettings.access.save')}
              </Button>
            </form>
          </CardContent>
        </Card>

        <Card className="ring-destructive/25">
          <CardHeader>
            <CardTitle role="heading" aria-level={2} className="flex items-center gap-2 text-destructive">
              <Trash2 className="size-4" />{t('psettings.danger.title')}
            </CardTitle>
            <CardDescription>{t('psettings.danger.desc')}</CardDescription>
          </CardHeader>
          <CardContent className="items-start gap-4">
            <label className="flex cursor-pointer items-start gap-2.5 text-sm">
              <input
                type="checkbox"
                checked={forceDelete}
                onChange={e => setForceDelete(e.target.checked)}
                className="mt-0.5 size-4 rounded border-input accent-destructive"
              />
              <span className="text-muted-foreground">
                {t('psettings.danger.alsoBuilds', { count: project.build_count ?? 0 })}
              </span>
            </label>
            {deleteError ? <ErrorAlert message={deleteError} /> : null}
            <ConfirmAction
              label={t('psettings.danger.title')}
              variant="destructive"
              title={t('psettings.danger.confirmTitle', { name: project.name })}
              description={forceDelete
                ? t('psettings.danger.forceDesc')
                : t('psettings.danger.safeDesc')}
              disabled={deleting}
              onConfirm={removeProject}
            />
          </CardContent>
        </Card>
      </div>
    </div>
  )
}

const webhookFormats = ['json', 'feishu', 'dingtalk', 'wecom', 'slack'] as const
type WebhookFormat = (typeof webhookFormats)[number]

function asWebhookFormat(value?: string): WebhookFormat {
  return webhookFormats.find(format => format === value) ?? 'json'
}
