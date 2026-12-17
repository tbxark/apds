import i18next from 'i18next'
import { lazy, Suspense, useCallback, useEffect, useLayoutEffect, useMemo, useState, useSyncExternalStore } from 'react'
import type { FormEvent } from 'react'
import { LayoutDashboard, LogOut, Moon, Settings2, Sun } from 'lucide-react'
import { useTranslation } from 'react-i18next'
import { Button } from '@/components/ui/button'
import { Card, CardContent, CardDescription, CardHeader } from '@/components/ui/card'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import { Api, HttpClient } from './api/swagger/Api'
import { useOverview } from './useRequest'
import { authRequest, errorMessage, projectTab, useColorScheme } from './console'
import type { Project, ProjectFilters } from './console'
import { ToastProvider } from './toast'
import { Brand, ErrorAlert, LanguageSwitch, LoadingState } from './ui'

const ProjectGrid = lazy(() => import('./ProjectGrid').catch(pageLoadFailed))
const ProjectDetail = lazy(() => import('./ProjectDetail').catch(pageLoadFailed))
const SystemSettings = lazy(() => import('./SystemSettings').catch(pageLoadFailed))

function pageLoadFailed() {
  // A deployment can replace the page chunk while the console is open.
  return { default: PageLoadError }
}

function PageLoadError() {
  const { t } = useTranslation()
  return <ErrorAlert message={t('app.pageLoadFailed')} retry={() => window.location.reload()} />
}

function subscribeHash(notify: () => void) {
  window.addEventListener('hashchange', notify)
  return () => window.removeEventListener('hashchange', notify)
}

function readHash() {
  return window.location.hash
}

// The GitHub callback redirects here with ?login_error=<reason>. Read it once at load.
const loginErrorKey = (() => {
  const reason = new URLSearchParams(window.location.search).get('login_error')
  if (!reason) return ''
  window.history.replaceState(null, '', window.location.pathname + window.location.hash)
  return reason === 'github_forbidden' ? 'auth.githubForbidden' : 'auth.githubFailed'
})()

export default function App() {
  const { t } = useTranslation()
  const [signedIn, setSignedIn] = useState<boolean>()
  const [sessionError, setSessionError] = useState(() => loginErrorKey && t(loginErrorKey))
  const client = useMemo(() => new Api(new HttpClient<never>({
    baseApiParams: { redirect: 'error' },
    customFetch: async (input, init) => {
      const response = await fetch(input, init)
      if (response.status === 401 && response.url.startsWith(`${window.location.origin}/v1/`)) setSignedIn(false)
      return response
    },
  })), [])

  useEffect(() => {
    const controller = new AbortController()
    authRequest('session', { signal: controller.signal }).then(() => {
      setSignedIn(true)
    }).catch((error: unknown) => {
      if (controller.signal.aborted) return
      if (!(error instanceof Response && error.status === 401)) setSessionError(errorMessage(error))
      setSignedIn(false)
    })
    return () => controller.abort()
  }, [])

  if (signedIn === undefined) {
    return (
      <main className="grid min-h-dvh place-items-center bg-muted/40">
        <LoadingState label={t('app.checkingSession')} />
      </main>
    )
  }
  if (!signedIn) return <Login onLogin={() => setSignedIn(true)} initialError={sessionError} />

  async function signOut() {
    await authRequest('logout', { method: 'POST' })
    setSessionError('')
    setSignedIn(false)
  }

  return (
    <ToastProvider>
      <Console client={client} signOut={signOut} />
    </ToastProvider>
  )
}

type Providers = { password: boolean; github: boolean }

function Login({ onLogin, initialError }: { onLogin: () => void; initialError: string }) {
  const { t } = useTranslation()
  const [error, setError] = useState(initialError)
  const [busy, setBusy] = useState(false)
  const [providers, setProviders] = useState<Providers>()

  useEffect(() => {
    const controller = new AbortController()
    fetch('/auth/providers', { redirect: 'error', signal: controller.signal })
      .then(response => response.ok ? response.json() as Promise<Providers> : Promise.reject(response))
      .then(setProviders)
      .catch((err: unknown) => {
        if (controller.signal.aborted) return
        setProviders({ password: true, github: false })
        setError(errorMessage(err))
      })
    return () => controller.abort()
  }, [])

  async function signIn(event: FormEvent<HTMLFormElement>) {
    event.preventDefault()
    const form = new FormData(event.currentTarget)
    setBusy(true)
    setError('')
    try {
      await authRequest('login', {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({ username: form.get('username'), password: form.get('password') }),
      })
      onLogin()
    } catch (err) {
      setError(errorMessage(err))
    } finally {
      setBusy(false)
    }
  }

  return (
    <main className="relative grid min-h-dvh place-items-center px-4 py-16">
      <div className="absolute top-4 right-4"><LanguageSwitch /></div>
      <div className="flex w-full max-w-sm flex-col items-center gap-6">
        <Brand />
        <Card className="w-full sm:[--card-spacing:--spacing(7)]">
          <CardHeader className="gap-2">
            <h1 className="text-xl font-semibold tracking-tight">{t('auth.title')}</h1>
            <CardDescription>{t(providers?.password === false ? 'auth.descriptionGitHub' : 'auth.description')}</CardDescription>
          </CardHeader>
          <CardContent className="grid gap-4">
            {!providers ? <LoadingState label={t('app.checkingSession')} /> : null}
            {providers?.password ? (
              <form className="grid gap-4" onSubmit={signIn}>
                <div className="grid gap-2">
                  <Label htmlFor="sign-in-username">{t('auth.username')}</Label>
                  <Input id="sign-in-username" name="username" autoComplete="username" required autoFocus />
                </div>
                <div className="grid gap-2">
                  <Label htmlFor="sign-in-password">{t('auth.password')}</Label>
                  <Input id="sign-in-password" name="password" type="password" autoComplete="current-password" required />
                </div>
                <Button type="submit" disabled={busy}>{busy ? t('auth.signingIn') : t('auth.signIn')}</Button>
              </form>
            ) : null}
            {providers?.password && providers.github ? (
              <div className="flex items-center gap-3 text-xs text-muted-foreground">
                <span className="h-px flex-1 bg-border" />
                {t('auth.or')}
                <span className="h-px flex-1 bg-border" />
              </div>
            ) : null}
            {providers?.github ? (
              <Button variant="outline" asChild>
                <a href="/auth/github/login">
                  <GitHubMark />
                  {t('auth.signInGitHub')}
                </a>
              </Button>
            ) : null}
            {error ? <ErrorAlert message={error} /> : null}
          </CardContent>
        </Card>
      </div>
    </main>
  )
}

function GitHubMark() {
  return (
    <svg viewBox="0 0 16 16" fill="currentColor" aria-hidden="true">
      <path d="M8 0C3.58 0 0 3.58 0 8c0 3.54 2.29 6.53 5.47 7.59.4.07.55-.17.55-.38 0-.19-.01-.82-.01-1.49-2.01.37-2.53-.49-2.69-.94-.09-.23-.48-.94-.82-1.13-.28-.15-.68-.52-.01-.53.63-.01 1.08.58 1.23.82.72 1.21 1.87.87 2.33.66.07-.52.28-.87.51-1.07-1.78-.2-3.64-.89-3.64-3.95 0-.87.31-1.59.82-2.15-.08-.2-.36-1.02.08-2.12 0 0 .67-.21 2.2.82a7.6 7.6 0 0 1 4 0c1.53-1.04 2.2-.82 2.2-.82.44 1.1.16 1.92.08 2.12.51.56.82 1.27.82 2.15 0 3.07-1.87 3.75-3.65 3.95.29.25.54.73.54 1.48 0 1.07-.01 1.93-.01 2.2 0 .21.15.46.55.38A8.01 8.01 0 0 0 16 8c0-4.42-3.58-8-8-8Z" />
    </svg>
  )
}

function Console({ client, signOut }: { client: Api<never>; signOut: () => Promise<void> }) {
  const { t } = useTranslation()
  const [projects, setProjects] = useState<Project[]>()
  const hash = useSyncExternalStore(subscribeHash, readHash)
  const match = /^#projects\/(\d+)(?:\/([^/]+))?$/.exec(hash)
  const isSettings = hash === '#settings'
  const current = projects?.find(project => project.id === match?.[1])
  const [filters, setFilters] = useState<ProjectFilters>({ query: '', platform: '', sort: 'updated' })
  const [projectError, setProjectError] = useState('')
  const [sessionError, setSessionError] = useState('')
  const [revision, reload] = useState(0)
  const [leaving, setLeaving] = useState(false)
  const { resolved, toggle } = useColorScheme()

  // Hash navigation keeps the previous document's scroll offset. Keep it only within a project.
  useLayoutEffect(() => {
    window.scrollTo(0, 0)
  }, [current?.id, isSettings])

  const refreshAll = useCallback(() => {
    setProjectError('')
    reload(value => value + 1)
  }, [])

  const overview = useOverview(client, revision, !isSettings && (!match || (!!projects && !current)))

  useEffect(() => {
    if (isSettings) return
    const controller = new AbortController()
    const { signal } = controller
    client.v1.projectsList({ signal }).then(({ data }) => {
      if (signal.aborted) return
      if (!data?.data) throw new Error(i18next.t('error.requestFailed'))
      setProjectError('')
      setProjects(data.data.projects?.filter((project): project is Project => !!project.id) ?? [])
    }).catch((err: unknown) => {
      if (!signal.aborted) setProjectError(errorMessage(err))
    })
    return () => controller.abort()
  }, [client, revision, isSettings])

  async function logout() {
    setLeaving(true)
    setSessionError('')
    try {
      await signOut()
    } catch (err) {
      setSessionError(errorMessage(err))
      setLeaving(false)
    }
  }

  return (
    <div className="min-h-dvh bg-background">
      <header className="sticky top-0 z-30 border-b bg-card/95 backdrop-blur-md">
        <div className="mx-auto flex min-h-15 w-full max-w-7xl flex-wrap items-center gap-x-4 gap-y-1 px-4 py-2 sm:px-6 md:gap-x-7 lg:px-10">
          <a className="flex shrink-0 rounded-lg" href="#projects" aria-label={t('nav.home')}><Brand /></a>
          <nav className="order-last flex w-full items-center gap-1 md:order-none md:w-auto" aria-label={t('nav.main')}>
            <Button asChild variant={isSettings ? 'ghost' : 'secondary'} size="sm" className="flex-1 px-3 md:flex-none">
              <a href="#projects" aria-current={isSettings ? undefined : 'page'}>
                <LayoutDashboard data-icon="inline-start" />{t('nav.dashboard')}
              </a>
            </Button>
            <Button asChild variant={isSettings ? 'secondary' : 'ghost'} size="sm" className="flex-1 px-3 md:flex-none">
              <a href="#settings" aria-current={isSettings ? 'page' : undefined}>
                <Settings2 data-icon="inline-start" />{t('nav.settings')}
              </a>
            </Button>
          </nav>
          <div className="ml-auto flex items-center gap-1 text-muted-foreground">
            <LanguageSwitch />
            <Button
              variant="ghost"
              size="icon-sm"
              type="button"
              aria-label={resolved === 'dark' ? t('nav.toLight') : t('nav.toDark')}
              title={resolved === 'dark' ? t('nav.toLight') : t('nav.toDark')}
              onClick={toggle}
            >
              {resolved === 'dark' ? <Sun className="size-4" /> : <Moon className="size-4" />}
            </Button>
            <Button
              variant="ghost"
              size="sm"
              type="button"
              className="px-2 sm:px-3"
              aria-label={t('nav.signOut')}
              onClick={logout}
              disabled={leaving}
            >
              <LogOut data-icon="inline-start" />
              <span className="hidden sm:inline">{t('nav.signOut')}</span>
            </Button>
          </div>
        </div>
      </header>
      <main className="mx-auto w-full max-w-7xl px-4 pt-5 pb-12 sm:px-6 sm:pt-7 lg:px-10">
        {sessionError ? <div className="mb-4"><ErrorAlert message={sessionError} /></div> : null}
        {!isSettings && projects && projectError ? (
          <div className="mb-4"><ErrorAlert message={projectError} retry={refreshAll} /></div>
        ) : null}
        <Suspense fallback={<LoadingState label={t('common.reading')} />}>
          {isSettings ? (
            <SystemSettings client={client} />
          ) : !projects ? (
            <Card className="gap-0">
              {projectError ? (
                <CardContent>
                  <ErrorAlert message={projectError} retry={refreshAll} />
                </CardContent>
              ) : (
                <LoadingState label={t('app.loadingDashboard')} />
              )}
            </Card>
          ) : current ? (
            <ProjectDetail
              key={current.id}
              tab={projectTab(match?.[2])}
              project={current}
              client={client}
              onChanged={updated => setProjects(previous => previous?.map(project => project.id === updated.id ? updated : project))}
              onDeleted={() => {
                setProjects(previous => previous?.filter(project => project.id !== current.id))
                refreshAll()
                window.location.hash = '#projects'
              }}
              onRefreshProjects={refreshAll}
            />
          ) : (
            <ProjectGrid
              client={client}
              projects={projects}
              overview={overview.data}
              overviewError={overview.error}
              overviewLoading={overview.loading}
              filters={filters}
              onFilters={setFilters}
              missing={!!match}
              onRefresh={refreshAll}
              onCreated={created => {
                setProjects(previous => [...(previous || []), created])
                refreshAll()
                window.location.hash = `#projects/${created.id}`
              }}
            />
          )}
        </Suspense>
      </main>
    </div>
  )
}
