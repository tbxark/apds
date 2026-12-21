import i18next from 'i18next'
import { useTranslation } from 'react-i18next'
import { useCallback, useState } from 'react'
import type { FormEvent } from 'react'
import { KeyRound, Plus, Terminal } from 'lucide-react'
import { Button } from '@/components/ui/button'
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from '@/components/ui/card'
import { DialogFooter } from '@/components/ui/dialog'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from '@/components/ui/table'
import type { Distributionv1Token } from './api/swagger/Api'
import { errorMessage, formatDate, formatRelative, pageSize, platforms } from './console'
import { useToast } from './toast-context'
import { CodeBlock, ConfirmAction, CopyField, ErrorAlert, ListState, Modal, Pagination } from './ui'
import { useRequest, useSystemSettings } from './useRequest'
import type { ProjectProps } from './projectTypes'

export function Tokens({ project, client }: ProjectProps) {
  const { t } = useTranslation()
  const [page, setPage] = useState(0)
  const [revision, reload] = useState(0)
  const [issuing, setIssuing] = useState(false)
  const [secret, setSecret] = useState('')
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState('')
  const { notify } = useToast()

  // Only supplies public_base_url for the snippets; the page falls back to this origin when it is unavailable.
  const settings = useSystemSettings(client)
  const serverUrl = settings.data?.public_base_url || window.location.origin
  const ext = project.platform === platforms.ios ? 'App.ipa' : 'App.apk'

  const loadTokens = useCallback(async (signal: AbortSignal) => {
    const { data } = await client.v1.projectsTokensList(project.id, { page, page_size: pageSize }, { signal })
    if (!data?.data) throw new Error(i18next.t('error.requestFailed'))
    return {
      ...data.data,
      tokens: data.data.tokens?.filter((token): token is Distributionv1Token & { id: string } => !!token.id),
    }
  }, [client, project.id, page])
  const results = useRequest(loadTokens, revision)
  const tokens = results.data?.tokens

  function close() {
    setIssuing(false)
    setSecret('')
    setError('')
  }

  async function create(event: FormEvent<HTMLFormElement>) {
    event.preventDefault()
    setError('')
    setBusy(true)
    try {
      const { data } = await client.v1.projectsTokensCreate(project.id, { name: String(new FormData(event.currentTarget).get('name')).trim() })
      if (!data.data?.secret) throw new Error(t('tokens.noSecret'))
      setSecret(data.data.secret)
      setPage(0)
      reload(value => value + 1)
    } catch (err) {
      setError(errorMessage(err))
    } finally {
      setBusy(false)
    }
  }

  async function revoke(id: string) {
    setError('')
    setBusy(true)
    try {
      await client.v1.tokensDelete(id)
      if (page > 0 && tokens?.length === 1) setPage(page - 1)
      reload(value => value + 1)
      notify(t('tokens.revoked'))
    } catch (err) {
      setError(errorMessage(err))
    } finally {
      setBusy(false)
    }
  }

  const cliSnippet = (tokenValue: string) =>
    `APDS_SERVER="${serverUrl}" \\\nAPDS_TOKEN="${tokenValue}" \\\napds upload --notes "Release build" ./path/to/${ext}`

  const ghActionsSnippet = `- uses: actions/setup-go@v5\n  with:\n    go-version: stable\n- name: Upload build to APDS\n  env:\n    APDS_SERVER: ${serverUrl}\n    APDS_TOKEN: \${{ secrets.APDS_TOKEN }}\n    APDS_NOTES: \${{ github.event.head_commit.message }}\n  run: go run github.com/tbxark/apds/cmd/apds@latest upload --notes "$APDS_NOTES" ./dist/${ext}`

  return (
    <div className="flex min-w-0 flex-col gap-5">
      <Card className="gap-0 pb-0">
        <CardHeader className="flex flex-wrap items-start justify-between gap-3 pb-4">
          <div className="space-y-1">
            <CardTitle role="heading" aria-level={2}>{t('tokens.title')}</CardTitle>
            <CardDescription>{t('tokens.desc')}</CardDescription>
          </div>
          <Button variant="outline" disabled={busy} onClick={() => { setError(''); setIssuing(true) }}>
            <Plus />{t('tokens.issue')}
          </Button>
        </CardHeader>
        {error && !issuing ? <CardContent className="pb-4"><ErrorAlert message={error} /></CardContent> : null}
        {!tokens?.length ? (
          <ListState
            loadingLabel={t('tokens.loading')}
            error={results.error}
            retry={() => reload(value => value + 1)}
            loading={results.loading}
            icon={KeyRound}
            title={t('tokens.none')}
            description={t('tokens.noneHint')}
          />
        ) : null}
        {tokens?.length ? (
          <div tabIndex={0} role="region" aria-label={t('tokens.listAria')} className="overflow-x-auto">
            <Table>
              <TableHeader className="border-t bg-muted/45">
                <TableRow>
                  <TableHead className="pl-4 sm:pl-6">{t('tokens.col.name')}</TableHead>
                  <TableHead>{t('tokens.col.prefix')}</TableHead>
                  <TableHead className="hidden sm:table-cell">{t('detail.createdAt')}</TableHead>
                  <TableHead className="hidden md:table-cell">{t('tokens.col.lastUsed')}</TableHead>
                  <TableHead className="pr-4 text-right sm:pr-6">{t('builds.col.actions')}</TableHead>
                </TableRow>
              </TableHeader>
              <TableBody>
                {tokens.map(token => (
                  <TableRow key={token.id}>
                    <TableCell className="py-3 pl-4 font-medium whitespace-normal wrap-anywhere sm:pl-6">{token.name}</TableCell>
                    <TableCell><code className="font-mono text-xs text-muted-foreground">{token.prefix}…</code></TableCell>
                    <TableCell className="hidden text-muted-foreground tabular-nums sm:table-cell">
                      {formatDate(token.created_at?.seconds)}
                    </TableCell>
                    <TableCell className="hidden text-muted-foreground tabular-nums md:table-cell">
                      {token.last_used_at?.seconds ? formatRelative(token.last_used_at.seconds) : t('tokens.neverUsed')}
                    </TableCell>
                    <TableCell className="pr-3 text-right sm:pr-4">
                      <ConfirmAction
                        label={t('tokens.revoke')}
                        title={t('tokens.revokeTitle')}
                        description={t('tokens.revokeDesc')}
                        disabled={busy}
                        onConfirm={() => revoke(token.id)}
                      />
                    </TableCell>
                  </TableRow>
                ))}
              </TableBody>
            </Table>
          </div>
        ) : null}
        {results.data ? <Pagination page={page} pages={results.data.total_page ?? 0} total={results.data.total_size} setPage={setPage} /> : null}
      </Card>

      <Card>
        <CardHeader>
          <CardTitle role="heading" aria-level={3} className="flex items-center gap-2 text-base">
            <Terminal className="size-4 text-muted-foreground" />{t('tokens.cli.title')}
          </CardTitle>
          <CardDescription>{t('tokens.cli.desc')}</CardDescription>
        </CardHeader>
        <CardContent className="grid gap-3 lg:grid-cols-2">
          <CodeBlock label={t('tokens.cli.shell')} code={cliSnippet('<YOUR_PROJECT_TOKEN>')} />
          <CodeBlock label={t('tokens.cli.github')} code={ghActionsSnippet} />
        </CardContent>
      </Card>

      {issuing ? (
        <Modal
          title={secret ? t('tokens.modal.issued') : t('tokens.modal.issue')}
          description={secret ? t('tokens.modal.copyNow') : undefined}
          close={close}
          busy={busy}
          className={secret ? 'sm:max-w-lg' : undefined}
        >
          {secret ? (
            <div className="grid gap-4">
              <CopyField label={t('tokens.secretLabel')} value={secret} />
              <CodeBlock label={t('tokens.cliCommand')} code={cliSnippet(secret)} />
              <DialogFooter><Button onClick={close}>{t('common.done')}</Button></DialogFooter>
            </div>
          ) : (
            <form className="grid gap-4" onSubmit={create}>
              <div className="grid gap-2">
                <Label htmlFor="token-name">{t('tokens.name')}</Label>
                <Input id="token-name" name="name" placeholder={t('tokens.namePlaceholder')} required maxLength={64} pattern="[A-Za-z0-9._\-]+" autoFocus />
                <p className="text-xs text-muted-foreground">{t('tokens.nameHint')}</p>
              </div>
              {error ? <ErrorAlert message={error} /> : null}
              <DialogFooter>
                <Button variant="outline" type="button" onClick={close} disabled={busy}>{t('common.cancel')}</Button>
                <Button type="submit" disabled={busy}>{busy ? t('tokens.issuing') : t('tokens.confirmIssue')}</Button>
              </DialogFooter>
            </form>
          )}
        </Modal>
      ) : null}
    </div>
  )
}

