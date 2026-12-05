import { useCallback, useEffect, useMemo, useState, useSyncExternalStore } from 'react'
import type { FormEvent } from 'react'
import { FolderKanban, LogOut, Moon, Settings2, Sun } from 'lucide-react'
import { Button } from '@/components/ui/button'
import { Card, CardContent, CardDescription, CardHeader } from '@/components/ui/card'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import { Api, HttpClient } from './api/swagger/Api'
import type { Distributionv1GetSystemOverviewResponse } from './api/swagger/Api'
import { authRequest, errorMessage, projectTab, useColorScheme } from './console'
import type { Project, ProjectFilters } from './console'
import ProjectDetail from './ProjectDetail'
import ProjectGrid from './ProjectGrid'
import SystemSettings from './SystemSettings'
import { ToastProvider } from './toast'
import { Brand, ErrorAlert, LoadingState } from './ui'

function subscribeHash(notify: () => void) {
  window.addEventListener('hashchange', notify)
  return () => window.removeEventListener('hashchange', notify)
}

function readHash() {
  return window.location.hash
}

export default function App() {
  const [signedIn, setSignedIn] = useState<boolean>()
  const [sessionError, setSessionError] = useState('')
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
        <LoadingState label="正在检查登录状态…" />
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

function Login({ onLogin, initialError }: { onLogin: () => void; initialError: string }) {
  const [error, setError] = useState(initialError)
  const [busy, setBusy] = useState(false)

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
    <main className="relative grid min-h-dvh place-items-center bg-background px-4 py-10">
      <div className="pointer-events-none absolute inset-0 bg-[radial-gradient(circle_at_top,oklch(0.9_0_0/0.45),transparent_55%)] dark:bg-[radial-gradient(circle_at_top,oklch(0.3_0_0/0.25),transparent_55%)]" />
      <Card className="relative w-full max-w-sm shadow-sm">
        <CardHeader className="gap-3">
          <Brand />
          <div className="space-y-1">
            <h1 className="text-xl font-semibold tracking-tight">登录分发控制台</h1>
            <CardDescription>请使用部署时配置的管理员账号与密码。</CardDescription>
          </div>
        </CardHeader>
        <CardContent>
          <form className="grid gap-4" onSubmit={signIn}>
            <div className="grid gap-2">
              <Label htmlFor="sign-in-username">管理员账号</Label>
              <Input id="sign-in-username" name="username" autoComplete="username" required autoFocus />
            </div>
            <div className="grid gap-2">
              <Label htmlFor="sign-in-password">密码</Label>
              <Input id="sign-in-password" name="password" type="password" autoComplete="current-password" required />
            </div>
            {error ? <ErrorAlert message={error} /> : null}
            <Button type="submit" disabled={busy}>{busy ? '正在登录…' : '登录'}</Button>
          </form>
        </CardContent>
      </Card>
    </main>
  )
}

function Console({ client, signOut }: { client: Api<never>; signOut: () => Promise<void> }) {
  const [projects, setProjects] = useState<Project[]>()
  const [overview, setOverview] = useState<Distributionv1GetSystemOverviewResponse>()
  const [publicBaseUrl, setPublicBaseUrl] = useState<string>()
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

  const refreshAll = useCallback(() => {
    reload(value => value + 1)
  }, [])

  useEffect(() => {
    const controller = new AbortController()
    Promise.all([
      client.v1.projectsList({ signal: controller.signal }),
      client.v1.systemOverviewList({ signal: controller.signal }).catch(() => null),
    ]).then(([projectsRes, overviewRes]) => {
      setProjects(projectsRes.data.data?.projects?.filter((project): project is Project => !!project.id) || [])
      if (overviewRes?.data.data) setOverview(overviewRes.data.data)
    }).catch((err: unknown) => {
      if (!controller.signal.aborted) setProjectError(errorMessage(err))
    })
    return () => controller.abort()
  }, [client, revision])

  useEffect(() => {
    const controller = new AbortController()
    client.v1.systemSettingsList({ signal: controller.signal }).then(({ data }) => {
      if (data.data?.public_base_url) setPublicBaseUrl(data.data.public_base_url)
    }).catch(() => {})
    return () => controller.abort()
  }, [client])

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
      <header className="sticky top-0 z-30 border-b bg-background/85 backdrop-blur-md">
        <div className="mx-auto flex h-14 w-full max-w-7xl items-center gap-3 px-4 sm:gap-6 sm:px-6 lg:px-10">
          <a className="shrink-0 rounded-lg" href="#projects" aria-label="APDS 工作台首页"><Brand /></a>
          <nav className="flex items-center gap-1" aria-label="主导航">
            <Button asChild variant={isSettings ? 'ghost' : 'secondary'} size="sm" className="px-2.5 sm:px-3">
              <a href="#projects" aria-current={isSettings ? undefined : 'page'}>
                <FolderKanban className="hidden size-4 sm:block" />工作台
              </a>
            </Button>
            <Button asChild variant={isSettings ? 'secondary' : 'ghost'} size="sm" className="px-2.5 sm:px-3">
              <a href="#settings" aria-current={isSettings ? 'page' : undefined}>
                <Settings2 className="hidden size-4 sm:block" />系统设置
              </a>
            </Button>
          </nav>
          <div className="ml-auto flex items-center gap-1">
            <Button
              variant="ghost"
              size="icon-sm"
              type="button"
              className="text-muted-foreground hover:text-foreground"
              aria-label={resolved === 'dark' ? '切换到浅色模式' : '切换到深色模式'}
              title={resolved === 'dark' ? '切换到浅色模式' : '切换到深色模式'}
              onClick={toggle}
            >
              {resolved === 'dark' ? <Sun className="size-4" /> : <Moon className="size-4" />}
            </Button>
            <Button
              variant="ghost"
              size="sm"
              type="button"
              className="px-2 text-muted-foreground hover:text-foreground sm:px-3"
              aria-label="退出登录"
              onClick={logout}
              disabled={leaving}
            >
              <LogOut className="size-4" />
              <span className="hidden sm:inline">退出登录</span>
            </Button>
          </div>
        </div>
      </header>
      <main className="mx-auto w-full max-w-7xl px-4 pt-6 pb-16 sm:px-6 sm:pt-8 lg:px-10">
        {sessionError ? <div className="mb-4"><ErrorAlert message={sessionError} /></div> : null}
        {isSettings ? (
          <SystemSettings client={client} onSwept={refreshAll} />
        ) : !projects ? (
          <Card className="gap-0">
            {projectError ? (
              <CardContent className="space-y-3 py-6">
                <ErrorAlert message={projectError} />
                <Button variant="outline" onClick={() => { setProjectError(''); refreshAll() }}>重新加载项目</Button>
              </CardContent>
            ) : (
              <LoadingState label="正在加载工作台…" />
            )}
          </Card>
        ) : current ? (
          <ProjectDetail
            key={current.id}
            tab={projectTab(match?.[2])}
            project={current}
            client={client}
            publicBaseUrl={publicBaseUrl}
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
            overview={overview}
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
      </main>
    </div>
  )
}
