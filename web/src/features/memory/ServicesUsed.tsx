import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { ShownError, shownError } from '@/components/ui/ShownError'
import { formatDate } from '@/i18n/format'
import { api } from '@/lib/api'

/**
 * Which connected services the person uses for what (#192): the words that
 * go with each, and a way to forget one or all. Nothing shows until there's
 * something learned.
 */
export function ServicesUsed() {
  const { t } = useTranslation('memory')
  const queryClient = useQueryClient()
  const key = ['memory', 'services']
  const query = useQuery({ queryKey: key, queryFn: () => api.getLearnedServices(), retry: false })
  const forget = useMutation({
    mutationFn: (service?: string) => api.forgetLearnedServices(service),
    onSuccess: () => queryClient.invalidateQueries({ queryKey: key }),
  })
  const services = query.data?.services ?? []
  if (services.length === 0) return null
  return (
    <section className="space-y-2" aria-labelledby="memory-services">
      <div className="flex flex-wrap items-end justify-between gap-2">
        <div>
          <h2 id="memory-services" className="label-caps">
            {t('services.title')}
          </h2>
          <p className="mt-0.5 text-xs text-ink-faint">{t('services.hint')}</p>
        </div>
        {services.length > 1 ? (
          <button type="button" className="btn-secondary btn-sm" disabled={forget.isPending} onClick={() => forget.mutate(undefined)}>
            {t('services.forgetAll')}
          </button>
        ) : null}
      </div>
      <ul className="space-y-2">
        {services.map((s) => {
          const used = s.words.filter((w) => w.in_use)
          const seen = s.words.filter((w) => !w.in_use)
          return (
            <li key={s.service} className="card flex items-start gap-3 !p-3.5">
              <div className="min-w-0 flex-1 space-y-1.5">
                <p className="text-[15px] text-ink" dir="auto">
                  {s.name}
                </p>
                {used.length > 0 ? (
                  <ul className="flex flex-wrap gap-1.5" aria-label={t('services.words', { service: s.name })}>
                    {used.map((w) => (
                      <li key={w.word} dir="auto" className="status-chip bg-raised text-ink">
                        {w.word}
                      </li>
                    ))}
                  </ul>
                ) : null}
                {seen.length > 0 ? (
                  <p dir="auto" className="break-words text-xs text-ink-faint">
                    {t('services.noticed', { words: seen.map((w) => w.word).join(', ') })}
                  </p>
                ) : null}
                <p className="text-xs text-ink-faint">{t('services.lastUsed', { date: formatDate(s.used_at) })}</p>
              </div>
              <button
                type="button"
                className="btn-secondary btn-sm shrink-0"
                aria-label={t('services.forgetLabel', { service: s.name })}
                disabled={forget.isPending}
                onClick={() => forget.mutate(s.service)}
              >
                {t('services.forget')}
              </button>
            </li>
          )
        })}
      </ul>
      {forget.isError ? <ShownError {...shownError(forget.error)} className="text-sm text-danger" /> : null}
    </section>
  )
}
