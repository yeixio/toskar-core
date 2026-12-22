import { useMutation, useQueryClient } from '@tanstack/react-query'
import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { ShownError, shownError } from '@/components/ui/ShownError'
import { api } from '@/lib/api'
import { SOURCES_KEY } from './mcpShared'

/**
 * Finishes a sign-in whose service sends the browser to 127.0.0.1, which is
 * Toskar only on Toskar's own computer. From another one the page doesn't
 * open, and the person pastes its address here.
 */
export function FinishSignIn() {
  const { t } = useTranslation('tools')
  const queryClient = useQueryClient()
  const [address, setAddress] = useState('')
  const finish = useMutation({
    mutationFn: () => api.finishMCPSignIn(address),
    onSettled: () => {
      void queryClient.invalidateQueries({ queryKey: SOURCES_KEY })
      void queryClient.invalidateQueries({ queryKey: ['tools'] })
    },
  })
  if (finish.isSuccess) {
    return (
      <p className="text-sm text-ink" role="status">
        {t('add.signedIn', { name: finish.data.name })}
      </p>
    )
  }
  return (
    <form
      className="space-y-2"
      onSubmit={(e) => {
        e.preventDefault()
        finish.mutate()
      }}
    >
      <p className="rounded-md bg-info/10 px-2.5 py-2 text-xs leading-relaxed text-ink">{t('add.pasteBackHelp')}</p>
      <label className="block text-sm">
        <span className="text-ink-muted">{t('add.pasteBack')}</span>
        <input
          className="field mt-1 w-full font-mono text-xs"
          value={address}
          autoComplete="off"
          spellCheck={false}
          placeholder="http://127.0.0.1:7331/mcp/oauth/callback?…"
          onChange={(e) => setAddress(e.target.value)}
        />
      </label>
      {finish.isError && <ShownError {...shownError(finish.error)} className="text-xs text-danger" />}
      <button type="submit" className="btn-primary px-3 py-1.5 text-xs" disabled={!address.trim() || finish.isPending}>
        {t(finish.isPending ? 'add.finishing' : 'add.finishSignIn')}
      </button>
    </form>
  )
}
