import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { api } from '@/lib/api'
import type { WebAPISpec } from '@/types/api'
import { ShownError, shownError } from '@/components/ui/ShownError'

const KEY = ['web-apis']
const METHODS = ['GET', 'POST', 'PUT', 'PATCH', 'DELETE']
// A header name, the same in every language.
const HEADER_PLACEHOLDER = 'Authorization'

/**
 * Web APIs as tools, with no code (#1139): paste an OpenAPI description
 * and pick its operations, or describe a single request. A GET reads; any
 * other call asks first. The key is kept apart and never shown again.
 */
export function WebAPIs() {
  const { t } = useTranslation('tools')
  const queryClient = useQueryClient()
  const list = useQuery({ queryKey: KEY, queryFn: () => api.listWebAPIs(), retry: false })
  const remove = useMutation({ mutationFn: (id: string) => api.deleteWebAPI(id), onSuccess: () => void queryClient.invalidateQueries({ queryKey: KEY }) })
  const [adding, setAdding] = useState(false)
  if (list.isError) return null
  const apis = list.data ?? []
  return (
    <section className="card space-y-3" aria-labelledby="web-apis-title">
      <div className="flex flex-wrap items-start justify-between gap-2">
        <div>
          <h2 id="web-apis-title" className="section-title">
            {t('webApis.title')}
          </h2>
          <p className="mt-1 max-w-2xl text-sm text-ink-muted">{t('webApis.description')}</p>
        </div>
        {!adding ? (
          <button type="button" className="btn-secondary px-3 py-1.5 text-xs" onClick={() => setAdding(true)}>
            {t('webApis.add')}
          </button>
        ) : null}
      </div>
      {apis.length > 0 ? (
        <ul className="divide-y divide-border">
          {apis.map((a) => (
            <li key={a.id} className="flex flex-wrap items-center justify-between gap-2 py-2">
              <div className="min-w-0">
                <p className="text-sm font-medium text-ink">{a.name}</p>
                <p className="truncate text-xs text-ink-faint">
                  {t('webApis.toolCount', { count: a.operations.length })} · {a.base_url}
                  {a.has_key ? ` · ${t('webApis.keyKept')}` : ''}
                </p>
              </div>
              <button
                type="button"
                className="btn-secondary px-3 py-1.5 text-xs"
                disabled={remove.isPending}
                aria-label={t('webApis.removeLabel', { name: a.name })}
                onClick={() => remove.mutate(a.id)}
              >
                {t('webApis.remove')}
              </button>
            </li>
          ))}
        </ul>
      ) : null}
      {remove.error && <ShownError {...shownError(remove.error)} className="text-sm text-danger" />}
      {adding ? <AddWebAPI onDone={() => setAdding(false)} /> : null}
    </section>
  )
}

function AddWebAPI({ onDone }: { onDone: () => void }) {
  const { t } = useTranslation('tools')
  const queryClient = useQueryClient()
  const [mode, setMode] = useState<'openapi' | 'request'>('openapi')
  const [name, setName] = useState('')
  const [openapi, setOpenapi] = useState('')
  const [spec, setSpec] = useState<WebAPISpec | null>(null)
  const [picked, setPicked] = useState<Set<string>>(new Set())
  const [method, setMethod] = useState('GET')
  const [address, setAddress] = useState('')
  const [summary, setSummary] = useState('')
  const [header, setHeader] = useState('')
  const [key, setKey] = useState('')
  const [local, setLocal] = useState(false)
  const preview = useMutation({
    mutationFn: () => api.previewWebAPI(openapi),
    onSuccess: (s) => {
      if (!s) return
      setSpec(s)
      setPicked(new Set(s.operations.slice(0, 40).map((o) => o.id)))
      if (!name) setName(s.title)
      if (!header && s.auth_header) setHeader(s.auth_header)
    },
  })
  const add = useMutation({
    mutationFn: () =>
      api.addWebAPI(
        mode === 'openapi'
          ? { name, openapi, operations: [...picked], auth_header: header || undefined, key: key || undefined, local_network: local }
          : { name, request: { method, path: address, summary }, auth_header: header || undefined, key: key || undefined, local_network: local },
      ),
    onSuccess: () => {
      void queryClient.invalidateQueries({ queryKey: KEY })
      void queryClient.invalidateQueries({ queryKey: ['tools'] })
      onDone()
    },
  })
  const ready = mode === 'openapi' ? spec != null && picked.size > 0 : address.trim() !== '' && summary.trim() !== ''
  return (
    <form
      className="space-y-3 rounded-lg border border-border p-3"
      aria-label={t('webApis.formTitle')}
      onSubmit={(e) => {
        e.preventDefault()
        if (ready) add.mutate()
      }}
    >
      <div className="flex flex-wrap gap-1.5" role="radiogroup" aria-label={t('webApis.formTitle')}>
        {(['openapi', 'request'] as const).map((m) => (
          <button
            key={m}
            type="button"
            role="radio"
            aria-checked={mode === m}
            className={mode === m ? 'btn-primary px-3 py-1.5 text-xs' : 'btn-secondary px-3 py-1.5 text-xs'}
            onClick={() => setMode(m)}
          >
            {t(`webApis.mode.${m}`)}
          </button>
        ))}
      </div>
      {mode === 'openapi' ? (
        <div className="space-y-2">
          <label className="block space-y-1">
            <span className="text-sm text-ink">{t('webApis.openapi')}</span>
            <textarea
              className="field min-h-[8rem] w-full font-mono text-xs"
              value={openapi}
              onChange={(e) => {
                setOpenapi(e.target.value)
                setSpec(null)
              }}
              placeholder={t('webApis.openapiPlaceholder')}
            />
          </label>
          <button type="button" className="btn-secondary px-3 py-1.5 text-xs" disabled={!openapi.trim() || preview.isPending} onClick={() => preview.mutate()}>
            {t('webApis.read')}
          </button>
          {preview.error && <ShownError {...shownError(preview.error)} className="text-sm text-danger" />}
          {spec ? (
            <fieldset className="space-y-1">
              <legend className="text-sm text-ink">{t('webApis.pick', { count: spec.operations.length })}</legend>
              <ul className="max-h-60 space-y-1 overflow-y-auto">
                {spec.operations.map((o) => (
                  <li key={o.id}>
                    <label className="flex items-start gap-2 text-sm">
                      <input
                        type="checkbox"
                        className="mt-1"
                        checked={picked.has(o.id)}
                        onChange={(e) => {
                          const next = new Set(picked)
                          if (e.target.checked) next.add(o.id)
                          else next.delete(o.id)
                          setPicked(next)
                        }}
                      />
                      <span>
                        <span className="font-mono text-xs text-ink-muted">
                          {o.method} {o.path}
                        </span>{' '}
                        {o.summary}
                        {o.method !== 'GET' ? <span className="ms-1 text-xs text-ink-faint">{t('webApis.asksFirst')}</span> : null}
                      </span>
                    </label>
                  </li>
                ))}
              </ul>
            </fieldset>
          ) : null}
        </div>
      ) : (
        <div className="flex flex-wrap items-end gap-2">
          <select className="field" value={method} onChange={(e) => setMethod(e.target.value)} aria-label={t('webApis.method')}>
            {METHODS.map((m) => (
              <option key={m} value={m}>
                {m}
              </option>
            ))}
          </select>
          <label className="min-w-[16rem] flex-1 space-y-1">
            <span className="text-sm text-ink">{t('webApis.address')}</span>
            <input className="field w-full" value={address} onChange={(e) => setAddress(e.target.value)} placeholder="https://api.example.com/orders/{id}" />
          </label>
          <label className="w-full space-y-1">
            <span className="text-sm text-ink">{t('webApis.summary')}</span>
            <input className="field w-full" value={summary} onChange={(e) => setSummary(e.target.value)} placeholder={t('webApis.summaryPlaceholder')} />
          </label>
        </div>
      )}
      <div className="grid gap-2 sm:grid-cols-3">
        <label className="space-y-1">
          <span className="text-sm text-ink">{t('webApis.name')}</span>
          <input className="field w-full" value={name} onChange={(e) => setName(e.target.value)} />
        </label>
        <label className="space-y-1">
          <span className="text-sm text-ink">{t('webApis.header')}</span>
          <input className="field w-full" value={header} onChange={(e) => setHeader(e.target.value)} placeholder={HEADER_PLACEHOLDER} />
        </label>
        <label className="space-y-1">
          <span className="text-sm text-ink">{t('webApis.key')}</span>
          <input className="field w-full" type="password" autoComplete="off" value={key} onChange={(e) => setKey(e.target.value)} />
        </label>
      </div>
      <label className="flex items-start gap-2 text-sm text-ink">
        <input type="checkbox" className="mt-1" checked={local} onChange={(e) => setLocal(e.target.checked)} />
        <span>
          {t('webApis.local')}
          <span className="block text-xs text-ink-faint">{t('webApis.localHint')}</span>
        </span>
      </label>
      {add.error && <ShownError {...shownError(add.error)} className="text-sm text-danger" />}
      <div className="flex gap-2">
        <button type="submit" className="btn-primary px-3 py-1.5 text-xs" disabled={!ready || add.isPending}>
          {t('webApis.save')}
        </button>
        <button type="button" className="btn-secondary px-3 py-1.5 text-xs" onClick={onDone}>
          {t('webApis.cancel')}
        </button>
      </div>
    </form>
  )
}
