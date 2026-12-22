import { useState } from 'react'
import { useMutation } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import i18n from '@/i18n'
import type { ConnectorField } from '@/types/api'
import { errorText } from '@/lib/errorText'
import { ShownError, shownOr, type Shown } from '@/components/ui/ShownError'

/** The stored settings a connection's form starts from: not its secrets,
 * which come back masked and are kept on the server when left blank. */
function storedSettings(fields: ConnectorField[], stored?: Record<string, string>): Record<string, string> {
  const out: Record<string, string> = {}
  for (const f of fields) {
    const v = stored?.[f.key]
    if (!f.secret && v) out[f.key] = v
  }
  return out
}

/**
 * What a service needs to connect. The form shows what's stored and sends
 * what changed on top of it, so changing one setting doesn't mean entering
 * the rest again. Secret fields left blank keep their stored value on the
 * server.
 */
export function ServiceForm({
  id,
  note,
  fields,
  stored: storedValues,
  submitLabel,
  submit,
  onDone,
  onCancel,
}: {
  id: string
  note?: string
  fields: ConnectorField[]
  stored?: Record<string, string>
  submitLabel: string
  submit: (values: Record<string, string>) => Promise<unknown>
  onDone: () => void
  onCancel: () => void
}) {
  const { t } = useTranslation('services')
  const [values, setValues] = useState<Record<string, string>>({})
  const [error, setError] = useState<Shown | null>(null)
  const connect = useMutation({
    mutationFn: () => submit({ ...storedSettings(fields, storedValues), ...values }),
    onSuccess: onDone,
    onError: (err) => setError(shownOr(err, i18n.t('services:generic'))),
  })

  // An error about one field, such as the address, is said at that field,
  // as a typing mistake rather than a problem to report (#1345).
  const errorField = typeof error?.details?.field === 'string' ? error.details.field : undefined
  const fieldError = errorField && fields.some((field) => field.key === errorField) ? errorField : undefined

  const fieldRow = (field: ConnectorField) => {
    const stored = storedValues?.[field.key]
    const wrong = fieldError === field.key && error
    return (
      <label key={field.key} className="block text-sm">
        <span className="text-ink-muted">
          {field.label}
          {field.optional && <span className="text-ink-faint">{t('optional')}</span>}
        </span>
        <input
          className="field mt-1 w-full"
          type={field.secret ? 'password' : 'text'}
          autoComplete="off"
          spellCheck={false}
          aria-invalid={wrong ? true : undefined}
          aria-describedby={wrong ? `${id}-${field.key}-error` : undefined}
          placeholder={field.secret && stored ? t('stored', { value: stored }) : field.placeholder ? t('example', { value: field.placeholder }) : undefined}
          defaultValue={field.secret ? '' : stored ?? ''}
          onChange={(e) => setValues((v) => ({ ...v, [field.key]: e.target.value }))}
        />
        {wrong && (
          <span id={`${id}-${field.key}-error`} role="alert" className="mt-1 block text-xs text-danger">
            {errorText(wrong.code, wrong.error, wrong.details)}
          </span>
        )}
        {field.help && <span className="mt-1 block text-xs text-ink-faint">{field.help}</span>}
      </label>
    )
  }

  return (
    <form
      className="mt-3 space-y-3"
      onSubmit={(e) => {
        e.preventDefault()
        connect.mutate()
      }}
    >
      {note && <p className="rounded-md bg-info/10 px-2.5 py-2 text-xs leading-relaxed text-ink">{note}</p>}
      {fields.filter((field) => !field.advanced).map(fieldRow)}
      {/* Settings most people leave, folded away (#1345). */}
      {fields.some((field) => field.advanced) && (
        <details className="text-sm">
          <summary className="cursor-pointer text-ink-muted">{t('advanced')}</summary>
          <div className="mt-2 space-y-3">{fields.filter((field) => field.advanced).map(fieldRow)}</div>
        </details>
      )}
      <div className="flex gap-2">
        <button type="submit" className="btn-primary px-3 py-1.5 text-xs" disabled={connect.isPending}>
          {connect.isPending ? t('checking') : submitLabel}
        </button>
        <button type="button" className="btn-secondary px-3 py-1.5 text-xs" onClick={onCancel}>
          {t('cancel')}
        </button>
      </div>
      {error && !fieldError && <ShownError {...error} className="mt-2 text-xs text-danger" />}
    </form>
  )
}
