import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { api } from '@/lib/api'
import { ShownError, shownError } from '@/components/ui/ShownError'

/**
 * Find things to remember (#1578): the main model reads the person's
 * imported chats on the Toskar computer and lists what it would remember,
 * each with the words it rests on. Nothing is saved until the person ticks
 * it and presses Remember.
 */
export function ImportSuggestions() {
  const { t } = useTranslation('settings')
  const queryClient = useQueryClient()
  const [picked, setPicked] = useState<Set<number>>(new Set())
  const [saved, setSaved] = useState<number | null>(null)
  const [kept, setKept] = useState<Set<string>>(new Set())
  const look = useQuery({
    queryKey: ['import-suggestions'],
    queryFn: () => api.getImportSuggestions(),
    retry: false,
    refetchInterval: (q) => (q.state.data?.state === 'running' ? 2000 : false),
  })
  const start = useMutation({
    mutationFn: () => api.startImportSuggestions(),
    onSuccess: (v) => {
      setPicked(new Set())
      setSaved(null)
      setKept(new Set())
      queryClient.setQueryData(['import-suggestions'], v)
    },
  })
  const data = look.data
  const suggestions = (data?.suggestions ?? []).filter((s) => !kept.has(s.content))
  const remember = useMutation({
    mutationFn: async () => {
      const chosen = suggestions.filter((_, i) => picked.has(i))
      for (const s of chosen) {
        await api.addMemory(s.content, s.category)
        setKept((k) => new Set(k).add(s.content))
      }
      return chosen.length
    },
    onSuccess: (n) => {
      setSaved(n)
      setPicked(new Set())
      void queryClient.invalidateQueries({ queryKey: ['memory'] })
    },
  })
  const toggle = (i: number) =>
    setPicked((s) => {
      const next = new Set(s)
      if (next.has(i)) next.delete(i)
      else next.add(i)
      return next
    })
  const running = data?.state === 'running'
  const looked = data?.state === 'done' || data?.state === 'failed'

  return (
    <div className="space-y-2">
      <div>
        <p className="text-sm font-medium text-ink">{t('history.import.suggest.title')}</p>
        <p className="mt-1 text-xs text-ink-muted">{t('history.import.suggest.hint')}</p>
      </div>
      {running ? (
        <p className="text-xs text-ink-muted">{t('history.import.suggest.reading', { read: data.read, total: data.total })}</p>
      ) : (
        <button type="button" className="btn-secondary" disabled={start.isPending} onClick={() => start.mutate()}>
          {looked ? t('history.import.suggest.again') : t('history.import.suggest.start')}
        </button>
      )}
      {start.error ? <ShownError {...shownError(start.error)} className="text-xs text-danger" /> : null}
      {data?.state === 'failed' && data.problem ? <p className="text-xs text-danger">{t('history.import.suggest.failed', { problem: data.problem })}</p> : null}
      {data?.state === 'done' && suggestions.length === 0 ? <p className="text-xs text-ink-muted">{t('history.import.suggest.none')}</p> : null}
      {suggestions.length > 0 ? (
        <>
          <ul className="max-h-80 space-y-2 overflow-y-auto rounded-lg border border-line/50 p-2 text-sm">
            {suggestions.map((s, i) => (
              <li key={`${s.conversation_id}-${i}`}>
                <label className="flex items-start gap-2">
                  <input type="checkbox" checked={picked.has(i)} onChange={() => toggle(i)} />
                  <span className="min-w-0">
                    <span className="block text-ink">{s.content}</span>
                    <span className="block text-xs text-ink-muted">{t('history.import.suggest.said', { evidence: s.evidence })}</span>
                    {s.title ? <span className="block truncate text-xs text-ink-muted">{t('history.import.suggest.from', { title: s.title })}</span> : null}
                  </span>
                </label>
              </li>
            ))}
          </ul>
          <button type="button" className="btn-primary" disabled={picked.size === 0 || remember.isPending} onClick={() => remember.mutate()}>
            {remember.isPending ? t('history.import.suggest.saving') : t('history.import.suggest.save', { count: picked.size })}
          </button>
        </>
      ) : null}
      {remember.error ? <ShownError {...shownError(remember.error)} className="text-xs text-danger" /> : null}
      {saved !== null ? <p className="text-sm text-ink">{t('history.import.suggest.saved', { count: saved })}</p> : null}
    </div>
  )
}
