import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { api } from '@/lib/api'
import { formatDateTime } from '@/i18n/format'
import type { WebAPI, WebAPIOperation, WebAPISpec } from '@/types/api'
import { ShownError, shownError } from '@/components/ui/ShownError'
import { ToolAccessPicker } from './ToolAccessPicker'

const KEY = ['web-apis']
const METHODS = ['GET', 'POST', 'PUT', 'PATCH', 'DELETE']
// A header name, the same in every language.
const HEADER_PLACEHOLDER = 'Authorization'
// A query parameter name, the same in every language.
const QUERY_PLACEHOLDER = 'api_key'

type Risk = 'read' | 'write'

/** What an operation does unless marked otherwise: a GET reads. */
const methodRisk = (o: WebAPIOperation): Risk => (o.method === 'GET' || o.method === 'HEAD' ? 'read' : 'write')
const riskOf = (o: WebAPIOperation): Risk => o.risk ?? methodRisk(o)

/** Marks an operation as only reading, or as changing things, which asks first (#1593). */
function RiskSelect({ op, value, onChange }: { op: WebAPIOperation; value: Risk; onChange: (r: Risk) => void }) {
  const { t } = useTranslation('tools')
  return (
    <select
      className="field ms-1 px-1 py-0.5 text-xs"
      value={value}
      aria-label={t('webApis.riskLabel', { op: op.summary })}
      onChange={(e) => onChange(e.target.value as Risk)}
    >
      <option value="read">{t('webApis.risk.read')}</option>
      <option value="write">{t('webApis.risk.write')}</option>
    </select>
  )
}

/** Where the key goes: a header, or a query parameter in the address. */
function KeyPlace({
  place,
  name,
  onPlace,
  onName,
}: {
  place: 'header' | 'query'
  name: string
  onPlace: (p: 'header' | 'query') => void
  onName: (n: string) => void
}) {
  const { t } = useTranslation('tools')
  return (
    <label className="space-y-1">
      <span className="text-sm text-ink">{t('webApis.keyPlace')}</span>
      <span className="flex gap-1">
        <select className="field" value={place} aria-label={t('webApis.keyPlace')} onChange={(e) => onPlace(e.target.value as 'header' | 'query')}>
          <option value="header">{t('webApis.inHeader')}</option>
          <option value="query">{t('webApis.inQuery')}</option>
        </select>
        <input
          className="field min-w-0 flex-1"
          value={name}
          aria-label={place === 'header' ? t('webApis.header') : t('webApis.queryName')}
          onChange={(e) => onName(e.target.value)}
          placeholder={place === 'header' ? HEADER_PLACEHOLDER : QUERY_PLACEHOLDER}
        />
      </span>
    </label>
  )
}

/**
 * Web APIs as tools, with no code (#1139): paste an OpenAPI description
 * and pick its operations, or describe a single request. A GET reads; any
 * other call asks first. The key is kept apart and never shown again.
 */
export function WebAPIs() {
  const { t } = useTranslation('tools')
  const queryClient = useQueryClient()
  const list = useQuery({
    queryKey: KEY,
    queryFn: () => api.listWebAPIs(),
    retry: false,
  })
  const remove = useMutation({
    mutationFn: (id: string) => api.deleteWebAPI(id),
    onSuccess: () => void queryClient.invalidateQueries({ queryKey: KEY }),
  })
  const [adding, setAdding] = useState(false)
  const [editing, setEditing] = useState<string | null>(null)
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
              <span className="flex gap-1.5">
                <button
                  type="button"
                  className="btn-secondary px-3 py-1.5 text-xs"
                  aria-expanded={editing === a.id}
                  aria-label={t('webApis.editLabel', { name: a.name })}
                  onClick={() => setEditing(editing === a.id ? null : a.id)}
                >
                  {t('webApis.edit')}
                </button>
                <button
                  type="button"
                  className="btn-secondary px-3 py-1.5 text-xs"
                  disabled={remove.isPending}
                  aria-label={t('webApis.removeLabel', { name: a.name })}
                  onClick={() => remove.mutate(a.id)}
                >
                  {t('webApis.remove')}
                </button>
              </span>
              {editing === a.id ? <EditWebAPI api={a} onDone={() => setEditing(null)} /> : null}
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
  const [specURL, setSpecURL] = useState('')
  const [risks, setRisks] = useState<Record<string, Risk>>({})
  const [keyPlace, setKeyPlace] = useState<'header' | 'query'>('header')
  const [spec, setSpec] = useState<WebAPISpec | null>(null)
  const [picked, setPicked] = useState<Set<string>>(new Set())
  const [method, setMethod] = useState('GET')
  const [address, setAddress] = useState('')
  const [summary, setSummary] = useState('')
  const [header, setHeader] = useState('')
  const [key, setKey] = useState('')
  const [local, setLocal] = useState(false)
  const preview = useMutation({
    mutationFn: () => api.previewWebAPI(openapi.trim() ? { openapi } : { openapi_url: specURL.trim(), local_network: local }),
    onSuccess: (s) => {
      if (!s) return
      setSpec(s)
      setRisks({})
      setPicked(new Set(s.operations.slice(0, 40).map((o) => o.id)))
      if (!name) setName(s.title)
      if (!header && s.auth_query) {
        setKeyPlace('query')
        setHeader(s.auth_query)
      } else if (!header && s.auth_header) setHeader(s.auth_header)
    },
  })
  const keyFields = {
    auth_header: keyPlace === 'header' ? header || undefined : undefined,
    auth_query: keyPlace === 'query' ? header || undefined : undefined,
    key: key || undefined,
  }
  const add = useMutation({
    mutationFn: () =>
      api.addWebAPI(
        mode === 'openapi'
          ? {
              name,
              ...(openapi.trim() ? { openapi } : { openapi_url: specURL.trim() }),
              operations: [...picked],
              risks: Object.keys(risks).length > 0 ? risks : undefined,
              ...keyFields,
              local_network: local,
            }
          : {
              name,
              request: { method, path: address, summary },
              ...keyFields,
              local_network: local,
            },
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
          <label className="block space-y-1">
            <span className="text-sm text-ink">{t('webApis.openapiURL')}</span>
            <input
              className="field w-full"
              value={specURL}
              disabled={openapi.trim() !== ''}
              onChange={(e) => {
                setSpecURL(e.target.value)
                setSpec(null)
              }}
              placeholder="https://api.example.com/openapi.json"
            />
          </label>
          <button
            type="button"
            className="btn-secondary px-3 py-1.5 text-xs"
            disabled={(!openapi.trim() && !specURL.trim()) || preview.isPending}
            onClick={() => preview.mutate()}
          >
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
                      </span>
                    </label>
                    {picked.has(o.id) ? (
                      <RiskSelect
                        op={o}
                        value={risks[o.id] ?? methodRisk(o)}
                        onChange={(r) => {
                          const next = { ...risks }
                          if (r === methodRisk(o)) delete next[o.id]
                          else next[o.id] = r
                          setRisks(next)
                        }}
                      />
                    ) : null}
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
        <KeyPlace place={keyPlace} name={header} onPlace={setKeyPlace} onName={setHeader} />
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

/** Changes an added API: its name, address, key, and which operations only read (#1593). */
function EditWebAPI({ api: a, onDone }: { api: WebAPI; onDone: () => void }) {
  const { t } = useTranslation('tools')
  const queryClient = useQueryClient()
  const [name, setName] = useState(a.name)
  const [base, setBase] = useState(a.base_url)
  const [keyPlace, setKeyPlace] = useState<'header' | 'query'>(a.auth_query ? 'query' : 'header')
  const [keyName, setKeyName] = useState(a.auth_query || a.auth_header || '')
  const [key, setKey] = useState('')
  const [dropKey, setDropKey] = useState(false)
  const [local, setLocal] = useState(!!a.local_network)
  const [risks, setRisks] = useState<Record<string, Risk>>(() => Object.fromEntries(a.operations.map((o) => [o.id, riskOf(o)])))
  const save = useMutation({
    mutationFn: () =>
      api.updateWebAPI(a.id, {
        name,
        base_url: base,
        auth_header: keyPlace === 'header' ? keyName : '',
        auth_query: keyPlace === 'query' ? keyName : '',
        key: dropKey ? '-' : key || undefined,
        local_network: local,
        risks,
      }),
    onSuccess: () => {
      void queryClient.invalidateQueries({ queryKey: KEY })
      void queryClient.invalidateQueries({ queryKey: ['tools'] })
      onDone()
    },
  })
  return (
    <form
      className="w-full space-y-3 rounded-lg border border-border p-3"
      aria-label={t('webApis.editLabel', { name: a.name })}
      onSubmit={(e) => {
        e.preventDefault()
        save.mutate()
      }}
    >
      <div className="grid gap-2 sm:grid-cols-2">
        <label className="space-y-1">
          <span className="text-sm text-ink">{t('webApis.name')}</span>
          <input className="field w-full" value={name} onChange={(e) => setName(e.target.value)} />
        </label>
        <label className="space-y-1">
          <span className="text-sm text-ink">{t('webApis.baseURL')}</span>
          <input className="field w-full" value={base} onChange={(e) => setBase(e.target.value)} />
        </label>
        <KeyPlace place={keyPlace} name={keyName} onPlace={setKeyPlace} onName={setKeyName} />
        <label className="space-y-1">
          <span className="text-sm text-ink">{t('webApis.key')}</span>
          <input
            className="field w-full"
            type="password"
            autoComplete="off"
            value={key}
            disabled={dropKey}
            placeholder={a.has_key ? t('webApis.keyKeptHint') : ''}
            onChange={(e) => setKey(e.target.value)}
          />
        </label>
      </div>
      {a.has_key ? (
        <label className="flex items-center gap-2 text-sm text-ink">
          <input type="checkbox" checked={dropKey} onChange={(e) => setDropKey(e.target.checked)} />
          {t('webApis.dropKey')}
        </label>
      ) : null}
      <label className="flex items-start gap-2 text-sm text-ink">
        <input type="checkbox" className="mt-1" checked={local} onChange={(e) => setLocal(e.target.checked)} />
        <span>
          {t('webApis.local')}
          <span className="block text-xs text-ink-faint">{t('webApis.localHint')}</span>
        </span>
      </label>
      <ul className="max-h-60 space-y-1 overflow-y-auto">
        {a.operations.map((o) => (
          <li key={o.id} className="text-sm">
            <span className="font-mono text-xs text-ink-muted">
              {o.method} {o.path}
            </span>{' '}
            {o.summary}
            <RiskSelect op={o} value={risks[o.id]} onChange={(r) => setRisks({ ...risks, [o.id]: r })} />
          </li>
        ))}
      </ul>
      <ToolAccessPicker source={`webapi:${a.id}`} name={a.name} />
      {a.version && a.version > 1 && a.updated_at ? (
        <p className="text-xs text-ink-faint">{t('webApis.version', { version: a.version, date: formatDateTime(a.updated_at) })}</p>
      ) : null}
      {save.error && <ShownError {...shownError(save.error)} className="text-sm text-danger" />}
      <div className="flex gap-2">
        <button type="submit" className="btn-primary px-3 py-1.5 text-xs" disabled={save.isPending || !name.trim()}>
          {t('webApis.saveEdit')}
        </button>
        <button type="button" className="btn-secondary px-3 py-1.5 text-xs" onClick={onDone}>
          {t('webApis.cancel')}
        </button>
      </div>
    </form>
  )
}
