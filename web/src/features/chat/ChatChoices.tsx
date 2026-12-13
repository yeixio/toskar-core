import { useState } from 'react'
import { useTranslation } from 'react-i18next'

/**
 * The options of a clarifying question as buttons (#1587). Choosing one
 * sends it as the person's answer. Without onChoose (an older message, or a
 * page that can't answer) they show as a plain list.
 */
export function ChatChoices({ choices, onChoose }: { choices: string[]; onChoose?: (choice: string) => void }) {
  const { t } = useTranslation('chat')
  const [chosen, setChosen] = useState<string | null>(null)
  if (!onChoose) {
    return (
      <ul className="my-2 list-disc space-y-1 ps-5 last:mb-0">
        {choices.map((c) => (
          <li key={c} dir="auto">
            {c}
          </li>
        ))}
      </ul>
    )
  }
  return (
    <div role="group" aria-label={t('choices.label')} className="my-2 flex flex-wrap gap-2 last:mb-0">
      {choices.map((c) => (
        <button
          key={c}
          type="button"
          dir="auto"
          disabled={chosen !== null}
          aria-pressed={chosen === c}
          onClick={() => {
            setChosen(c)
            onChoose(c)
          }}
          className="rounded-full border border-primary/40 px-3 py-1 text-sm text-primary transition hover:bg-primary/10 disabled:cursor-default disabled:opacity-60 aria-pressed:bg-primary/10"
        >
          {c}
        </button>
      ))}
    </div>
  )
}
