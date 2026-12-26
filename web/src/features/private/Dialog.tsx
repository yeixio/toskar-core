import { useId, type ReactNode } from 'react'
import { useDialog } from '@/lib/useDialog'

/** A modal dialog of the private notes page: its title, then its content. */
export function Dialog({ title, onClose, wide, children }: { title: string; onClose: () => void; wide?: boolean | 'table'; children: ReactNode }) {
  const id = useId()
  const ref = useDialog(true, onClose)
  return (
    <div ref={ref} className="fixed inset-0 z-50 flex items-end justify-center scrim p-4 sm:items-center" role="dialog" aria-modal="true" aria-labelledby={id}>
      <div className={['card max-h-full w-full space-y-4 overflow-y-auto shadow-panel', wide === 'table' ? 'max-w-4xl' : wide ? 'max-w-xl' : 'max-w-md'].join(' ')}>
        <h2 id={id} className="break-words font-display text-lg font-semibold text-ink">
          {title}
        </h2>
        {children}
      </div>
    </div>
  )
}
