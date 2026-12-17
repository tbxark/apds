import { useEffect, useRef, useState } from 'react'

export function useCopy(value: string) {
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
