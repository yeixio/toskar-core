import { useTranslation } from 'react-i18next'

/** The parts of a JSON Schema property a form can be made from. */
interface Property {
  type?: string | string[]
  title?: string
  description?: string
  enum?: unknown[]
  default?: unknown
  items?: { type?: string }
}

interface Schema {
  properties?: Record<string, Property>
  required?: string[]
}

type Field = 'text' | 'number' | 'boolean' | 'choice' | 'lines'

function fieldOf(p: Property): Field | null {
  if (Array.isArray(p.enum)) return 'choice'
  const type = Array.isArray(p.type) ? p.type.find((v) => v !== 'null') : p.type
  if (type === 'string') return 'text'
  if (type === 'number' || type === 'integer') return 'number'
  if (type === 'boolean') return 'boolean'
  if (type === 'array' && p.items?.type === 'string') return 'lines'
  return null
}

/** What an event asks for before it can be waited for, such as a city (#587). */
export function EventArguments({ schema, values, onChange }: { schema?: unknown; values: Record<string, unknown>; onChange: (values: Record<string, unknown>) => void }) {
  const { t } = useTranslation('automations')
  const { properties = {}, required = [] } = (schema ?? {}) as Schema
  const entries = Object.entries(properties)
  if (entries.length === 0) return null
  function set(key: string, value: unknown) {
    const next = { ...values }
    // One left empty isn't sent, so the event's own default holds.
    if (value === undefined || value === '' || (Array.isArray(value) && value.length === 0)) delete next[key]
    else next[key] = value
    onChange(next)
  }
  return (
    <>
      {entries.map(([key, p]) => {
        const field = fieldOf(p)
        const needed = required.includes(key)
        const label = p.title || key
        const hint = p.description ? <span className="block text-xs text-ink-faint">{p.description}</span> : null
        const value = values[key]
        const usual = p.default === undefined || p.default === null || typeof p.default === 'object' ? '' : String(p.default)
        if (field === null) {
          return needed ? (
            <p key={key} className="text-sm text-danger">
              {t('form.eventCantAsk', { name: label })}
            </p>
          ) : null
        }
        if (field === 'boolean') {
          return (
            <label key={key} className="flex items-start gap-2 text-sm">
              <input type="checkbox" className="mt-1" checked={Boolean(value ?? p.default)} onChange={(event) => set(key, event.target.checked)} />
              <span>
                {label}
                {hint}
              </span>
            </label>
          )
        }
        return (
          <label key={key} className="block space-y-1 text-sm">
            <span className="text-ink-muted">{label}</span>
            {field === 'choice' ? (
              <select
                className="field w-full"
                value={value === undefined ? '' : JSON.stringify(value)}
                required={needed}
                onChange={(event) => set(key, event.target.value ? JSON.parse(event.target.value) : undefined)}
              >
                <option value="">{needed ? '' : usual || t('form.eventAny')}</option>
                {(p.enum ?? []).map((choice) => (
                  <option key={JSON.stringify(choice)} value={JSON.stringify(choice)}>
                    {String(choice)}
                  </option>
                ))}
              </select>
            ) : field === 'lines' ? (
              <textarea
                className="field min-h-16 w-full"
                defaultValue={Array.isArray(value) ? value.join('\n') : ''}
                required={needed}
                placeholder={t('form.eventOnePerLine')}
                onChange={(event) =>
                  set(
                    key,
                    event.target.value
                      .split('\n')
                      .map((line) => line.trim())
                      .filter(Boolean),
                  )
                }
              />
            ) : (
              <input
                className="field w-full"
                type={field === 'number' ? 'number' : 'text'}
                step={p.type === 'integer' ? 1 : 'any'}
                value={value === undefined ? '' : String(value)}
                placeholder={usual}
                required={needed}
                spellCheck={false}
                onChange={(event) => set(key, field === 'number' && event.target.value !== '' ? Number(event.target.value) : event.target.value)}
              />
            )}
            {hint}
          </label>
        )
      })}
    </>
  )
}
