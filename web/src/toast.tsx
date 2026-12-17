import { useCallback, useEffect, useMemo, useRef, useState } from 'react'
import type { ReactNode } from 'react'
import { CheckCircle2, CircleAlert, Info, X } from 'lucide-react'
import { useTranslation } from 'react-i18next'
import { Button } from '@/components/ui/button'
import { cn } from '@/lib/utils'
import { ToastContext } from './toast-context'
import type { ToastTone } from './toast-context'

interface ToastItem {
  id: number
  tone: ToastTone
  message: string
}

// Returns true when the browser announced the message itself, so the live region must stay silent.
function announce(message: string) {
  const doc = document as Document & { ariaNotify?: (text: string, opts?: { priority?: string }) => void }
  if (typeof doc.ariaNotify !== 'function') return false
  try {
    doc.ariaNotify(message, { priority: 'normal' })
    return true
  } catch {
    return false
  }
}

export function ToastProvider({ children }: { children: ReactNode }) {
  const { t } = useTranslation()
  const [items, setItems] = useState<ToastItem[]>([])
  // The counter changes the live region's key, so an identical message is announced again.
  const [live, setLive] = useState({ id: 0, message: '' })
  const nextID = useRef(1)
  const containerRef = useRef<HTMLDivElement>(null)
  const paused = useRef(false)
  const timers = useRef<Map<number, number>>(new Map())

  const dismiss = useCallback((id: number) => {
    const timer = timers.current.get(id)
    if (timer !== undefined) {
      window.clearTimeout(timer)
      timers.current.delete(id)
    }
    setItems(prev => prev.filter(item => item.id !== id))
  }, [])

  const notify = useCallback((message: string, tone: ToastTone = 'success') => {
    const id = nextID.current++
    setItems(prev => [...prev.slice(-3), { id, tone, message }])
    if (!announce(message)) setLive(prev => ({ id: prev.id + 1, message }))

    function schedule(delay: number) {
      const existing = timers.current.get(id)
      if (existing !== undefined) window.clearTimeout(existing)
      const handle = window.setTimeout(() => {
        if (paused.current) {
          schedule(1800)
          return
        }
        dismiss(id)
      }, delay)
      timers.current.set(id, handle)
    }

    schedule(tone === 'error' ? 6000 : 3800)
  }, [dismiss])

  useEffect(() => {
    const el = containerRef.current as (HTMLDivElement & { showPopover?: () => void; hidePopover?: () => void }) | null
    if (!el || typeof el.showPopover !== 'function') return
    try {
      if (items.length > 0 && !el.matches(':popover-open')) {
        el.showPopover()
      } else if (items.length === 0 && el.matches(':popover-open')) {
        el.hidePopover()
      }
    } catch {
      // Graceful fallback when popover API is unavailable or already in state.
    }
  }, [items.length])

  useEffect(() => {
    const activeTimers = timers.current
    return () => {
      for (const timer of activeTimers.values()) window.clearTimeout(timer)
      activeTimers.clear()
    }
  }, [])

  const value = useMemo(() => ({ notify }), [notify])

  return (
    <ToastContext.Provider value={value}>
      {children}
      <p className="sr-only">{t('toast.srHeading')}</p>
      <div className="sr-only" aria-live="polite" aria-atomic="true">
        <span key={live.id}>{live.message}</span>
      </div>
      <div
        ref={containerRef}
        {...({ popover: 'manual' } as Record<string, string>)}
        role="region"
        aria-label={t('toast.region')}
        className={cn(
          'apds-toast-popover fixed inset-auto right-4 bottom-4 left-4 z-50 flex flex-col items-end gap-2 sm:left-auto sm:w-96',
          items.length === 0 && 'pointer-events-none hidden',
        )}
        onMouseEnter={() => { paused.current = true }}
        onMouseLeave={() => { paused.current = false }}
        onFocusCapture={() => { paused.current = true }}
        onBlurCapture={() => { paused.current = false }}
      >
        {items.map(item => (
          <div
            key={item.id}
            className={cn(
              'pointer-events-auto flex w-full items-start gap-2.5 rounded-xl border bg-popover px-3.5 py-3 text-sm text-popover-foreground shadow-lg ring-1 ring-border/50',
              item.tone === 'error' && 'border-destructive/40',
            )}
          >
            {item.tone === 'success' ? <CheckCircle2 className="mt-0.5 size-4 shrink-0 text-success" aria-hidden="true" /> : null}
            {item.tone === 'error' ? <CircleAlert className="mt-0.5 size-4 shrink-0 text-destructive" aria-hidden="true" /> : null}
            {item.tone === 'info' ? <Info className="mt-0.5 size-4 shrink-0 text-muted-foreground" aria-hidden="true" /> : null}
            <p className="min-w-0 flex-1 leading-5 wrap-anywhere">{item.message}</p>
            <Button
              type="button"
              variant="ghost"
              size="icon-xs"
              className="-mr-1 shrink-0 text-muted-foreground hover:text-foreground"
              aria-label={t('toast.dismiss')}
              onClick={() => dismiss(item.id)}
            >
              <X className="size-3.5" />
            </Button>
          </div>
        ))}
      </div>
    </ToastContext.Provider>
  )
}
