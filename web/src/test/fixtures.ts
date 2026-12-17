import { vi } from 'vitest'
import type { Api } from '../api/swagger/Api'
import { platforms } from '../console'
import type { Project } from '../console'

export const project: Project = {
  id: '100',
  name: 'Demo',
  platform: platforms.ios,
  bundle_id: 'com.example.demo',
  slug: 'demo',
  max_builds: 0,
}

type Handlers = Record<string, ReturnType<typeof vi.fn>>

// A client whose v1 methods are the given mocks; calling any other method fails the test loudly.
export function fakeClient(handlers: Handlers): Api<never> {
  const v1 = new Proxy(handlers, {
    get(target, name: string) {
      if (name in target) return target[name]
      throw new Error(`unexpected API call: v1.${name}`)
    },
  })
  return { v1 } as unknown as Api<never>
}

export const ok = <T>(data: T) => Promise.resolve({ data: { data } })
