import { useQueryClient } from '@tanstack/react-query'
import { useEffect, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { api } from '@/lib/api'
import type { VoiceFillers } from '@/types/api'

// The kinds of phrase voice chat says while an answer waits on a tool
// (#1493), as toskar-core's voice_filler_phrases.go names them.
const PHRASE_KINDS = ['web', 'files', 'data', 'calendar', 'home', 'messages', 'code', 'media', 'other', 'still'] as const

const languageNames = (tag: string, ui: string) => {
  try {
    return new Intl.DisplayNames([ui], { type: 'language' }).of(tag) ?? tag
  } catch {
    return tag
  }
}

/** A person's own phrases for voice chat, by kind, added to Toskar's or in their place (#1493). */
export function VoicePhrases({ value }: { value?: VoiceFillers }) {
  const { t, i18n } = useTranslation('settings')
  const queryClient = useQueryClient()
  const [kind, setKind] = useState<(typeof PHRASE_KINDS)[number]>('web')
  const [draft, setDraft] = useState<Record<string, string>>({})
  const [replace, setReplace] = useState(false)
  const [saved, setSaved] = useState(false)
  const [error, setError] = useState('')
  const language = (value?.language || i18n.language || 'en').split('-')[0]

  useEffect(() => {
    const next: Record<string, string> = {}
    for (const k of PHRASE_KINDS) next[k] = (value?.phrases?.[k] ?? []).join('\n')
    setDraft(next)
    setReplace(value?.replace ?? false)
  }, [value])

  const save = () => {
    const phrases: Record<string, string[]> = {}
    for (const k of PHRASE_KINDS) {
      const list = (draft[k] ?? '')
        .split('\n')
        .map((s) => s.trim())
        .filter(Boolean)
      if (list.length) phrases[k] = list
    }
    setError('')
    void api
      .setMyPreferences({ voice_fillers: { replace, language: (i18n.language || 'en').split('-')[0], phrases } })
      .then(() => {
        setSaved(true)
        return queryClient.invalidateQueries({ queryKey: ['settings'] })
      })
      .catch((e: unknown) => setError(e instanceof Error ? e.message : String(e)))
  }

  return (
    <div className="space-y-3 border-t border-line pt-4">
      <div>
        <h2 className="section-title">{t('voice.phrases.title')}</h2>
        <p className="mt-1 text-sm text-ink-muted">{t('voice.phrases.hint', { language: languageNames(language, i18n.language || 'en') })}</p>
      </div>
      <label htmlFor="voice-phrase-kind" className="block text-sm font-medium">
        {t('voice.phrases.kind')}
      </label>
      <select id="voice-phrase-kind" className="field w-full max-w-xs" value={kind} onChange={(e) => setKind(e.target.value as typeof kind)}>
        {PHRASE_KINDS.map((k) => (
          <option key={k} value={k}>
            {t(`voice.phrases.kinds.${k}`)}
          </option>
        ))}
      </select>
      <textarea
        aria-label={t(`voice.phrases.kinds.${kind}`)}
        className="field min-h-24 w-full"
        placeholder={t('voice.phrases.placeholder')}
        value={draft[kind] ?? ''}
        onChange={(e) => {
          setSaved(false)
          setDraft({ ...draft, [kind]: e.target.value })
        }}
      />
      <label className="flex items-start gap-2 text-sm">
        <input
          type="checkbox"
          className="mt-1"
          checked={replace}
          onChange={() => {
            setSaved(false)
            setReplace(!replace)
          }}
        />
        <span>
          {t('voice.phrases.replace')}
          <span className="block text-ink-muted">{t('voice.phrases.replaceHint')}</span>
        </span>
      </label>
      <div className="flex items-center gap-3">
        <button type="button" className="btn-secondary" onClick={save}>
          {t('voice.phrases.save')}
        </button>
        {saved ? <span className="text-sm text-ink-muted">{t('voice.phrases.saved')}</span> : null}
        {error ? <span className="text-sm text-danger">{error}</span> : null}
      </div>
    </div>
  )
}
