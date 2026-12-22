import { useTranslation } from 'react-i18next'

/** The animals an alert can be for, as the server lists them. */
const ANIMALS = ['bear', 'moose', 'mountain_lion', 'wolf', 'boar', 'deer', 'coyote', 'fox', 'raccoon', 'dog', 'cat']

/** Chooses the animals an alert is for (#1508): any one of them, or a list, never none. */
export function AnimalPicker({ value, animals = ANIMALS, disabled = false, onChange }: { value: string[]; animals?: string[]; disabled?: boolean; onChange: (animals: string[]) => void }) {
  const { t } = useTranslation('automations')
  const any = value.includes('any')
  function toggle(id: string) {
    const next = value.includes(id) ? value.filter((x) => x !== id) : [...value.filter((x) => x !== 'any'), id]
    if (next.length > 0) onChange(next)
  }
  return (
    <fieldset className="space-y-2 text-sm" disabled={disabled}>
      <legend className="text-ink-muted">{t('animals.which')}</legend>
      <div className="flex flex-wrap gap-1.5">
        <button type="button" className="chat-suggestion" aria-pressed={any} onClick={() => onChange(any ? ['bear', 'moose', 'deer'] : ['any'])}>
          {any ? '✓ ' : ''}
          {t('animals.any')}
        </button>
        {animals.map((id) => {
          const on = !any && value.includes(id)
          return (
            <button key={id} type="button" className="chat-suggestion" aria-pressed={on} onClick={() => toggle(id)}>
              {on ? '✓ ' : ''}
              {t(`animals.kinds.${id}`)}
            </button>
          )
        })}
      </div>
    </fieldset>
  )
}
