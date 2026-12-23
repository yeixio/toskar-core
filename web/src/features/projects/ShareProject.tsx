import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { useNavigate } from 'react-router-dom'
import { api } from '@/lib/api'
import { ShownError, shownError } from '@/components/ui/ShownError'
import type { Project, ProjectAccess } from '@/types/api'

/**
 * Who else may open the person's project (#1364): nobody, or each one to
 * view, or to view and chat. Not shown when there's no one to share with.
 */
export function ShareProject({ project }: { project: Project }) {
  const { t } = useTranslation('projects')
  const queryClient = useQueryClient()
  const key = ['project', project.id, 'members']
  const people = useQuery({ queryKey: key, queryFn: () => api.getProjectMembers(project.id), retry: false })
  const share = useMutation({
    mutationFn: ({ person, access }: { person: string; access: ProjectAccess | '' }) =>
      api.shareProject(
        project.id,
        (people.data ?? []).map((m) => (m.person_id === person ? { ...m, access } : m)).filter((m) => m.access !== ''),
      ),
    onSuccess: (next) => {
      if (next) queryClient.setQueryData(['project', project.id], next)
      void queryClient.invalidateQueries({ queryKey: key })
      void queryClient.invalidateQueries({ queryKey: ['projects'] })
      void queryClient.invalidateQueries({ queryKey: ['project', project.id, 'chats'] })
    },
  })
  if (!people.data || people.data.length === 0) return null
  return (
    <section className="card space-y-3" aria-labelledby="project-share">
      <div>
        <h2 id="project-share" className="font-display text-base font-semibold text-ink">
          {t('share.title')}
        </h2>
        <p className="mt-1 text-sm text-ink-muted">{t('share.hint')}</p>
      </div>
      <ul className="space-y-2">
        {people.data.map((m) => (
          <li key={m.person_id} className="flex flex-wrap items-center justify-between gap-2">
            <span className="min-w-0 truncate text-sm text-ink">{m.name}</span>
            <select
              className="field"
              value={m.access}
              disabled={share.isPending || people.isFetching}
              aria-label={t('share.accessFor', { name: m.name })}
              onChange={(event) => share.mutate({ person: m.person_id, access: event.target.value as ProjectAccess | '' })}
            >
              <option value="">{t('share.none')}</option>
              <option value="view">{t('share.view')}</option>
              <option value="chat">{t('share.chat')}</option>
            </select>
          </li>
        ))}
      </ul>
      {share.error ? <ShownError {...shownError(share.error)} role="alert" /> : null}
    </section>
  )
}

/** A project someone shared with the person: leave it. */
export function LeaveProject({ project }: { project: Project }) {
  const { t } = useTranslation('projects')
  const navigate = useNavigate()
  const queryClient = useQueryClient()
  const leave = useMutation({
    mutationFn: () => api.leaveProject(project.id),
    onSuccess: () => {
      void queryClient.invalidateQueries({ queryKey: ['projects'] })
      void queryClient.invalidateQueries({ queryKey: ['conversations'] })
      navigate('/chat')
    },
  })
  return (
    <section className="card space-y-3">
      <div>
        <h2 className="font-display text-base font-semibold text-ink">{t('shared.leaveTitle')}</h2>
        <p className="mt-1 text-sm text-ink-muted">{t('shared.leaveHint', { name: project.owner_name })}</p>
      </div>
      <button type="button" className="btn-secondary" disabled={leave.isPending} onClick={() => leave.mutate()}>
        {t('shared.leave')}
      </button>
      {leave.error ? <ShownError {...shownError(leave.error)} role="alert" /> : null}
    </section>
  )
}
