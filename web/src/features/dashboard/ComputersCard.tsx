import { useQuery } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { Link } from 'react-router-dom'
import { LoadError } from '@/components/ui/LoadError'
import { describeNodeHardware } from '@/features/nodes/nodePresentation'
import { memoryUsePercent } from '@/features/performance/performanceFormat'
import { formatList } from '@/i18n/format'
import { api } from '@/lib/api'
import type { LiveFigures, Node } from '@/types/api'
import { Card, Ring } from './parts'

/** What a computer's rings show, 0 to 100; a figure it can't give is absent. */
function figures(node: Node, live?: LiveFigures): { gpu?: number; cpu?: number; memory?: number } {
  const now = live?.current
  const busy = (now?.gpus ?? []).map((g) => g.busy_percent).filter((v): v is number => v != null)
  const memory =
    now?.memory_used_bytes != null && now.memory_total_bytes
      ? (now.memory_used_bytes / now.memory_total_bytes) * 100
      : memoryUsePercent(node.hardware?.memory?.total_bytes, node.hardware?.memory?.available_bytes)
  return { gpu: busy.length > 0 ? Math.max(...busy) : undefined, cpu: now?.cpu_percent, memory: memory ?? undefined }
}

/** Each computer as it is now: how busy, and the models it runs. */
export function ComputersCard({ className }: { className?: string }) {
  const { t } = useTranslation('dashboard')
  const nodes = useQuery({ queryKey: ['nodes'], queryFn: () => api.getNodes(), retry: false, refetchInterval: 10_000 })
  const running = useQuery({ queryKey: ['models-running'], queryFn: () => api.listRunningModels(), retry: false, refetchInterval: 10_000 })
  const live = useQuery({ queryKey: ['performance-live'], queryFn: () => api.getLiveFigures(), retry: false, refetchInterval: 5_000 })
  const fleet = (nodes.data ?? []).filter((n) => n.is_local || n.paired)

  return (
    <Card title={t('computers.title')} note={t('computers.now')} className={className}>
      {nodes.isError && !nodes.data ? (
        <LoadError compact error={nodes.error} onRetry={() => void nodes.refetch()} retrying={nodes.isFetching} />
      ) : null}
      <ul className="grid gap-3 sm:grid-cols-[repeat(auto-fit,minmax(13rem,1fr))]">
        {fleet.map((node) => {
          const on = node.is_local || node.status === 'online'
          const hw = describeNodeHardware(node.hardware)
          const now = figures(node, live.data?.find((f) => f.node_id === node.id))
          const models = (running.data ?? []).filter((r) => r.node_id === node.id).map((r) => r.display_name)
          return (
            <li key={node.id} className="flex flex-col rounded-lg border border-line/60 p-3.5">
              <div className="flex items-start justify-between gap-2">
                <div className="min-w-0">
                  <Link to="/settings/computers" className="block truncate text-sm font-medium text-ink hover:underline">
                    {node.name}
                  </Link>
                  {hw.primary ? <p className="truncate text-xs text-ink-muted">{hw.primary}</p> : null}
                </div>
                <span className={['shrink-0 text-xs font-medium', on ? 'text-success' : 'text-ink-muted'].join(' ')}>
                  <span aria-hidden>{on ? '● ' : '○ '}</span>
                  {on ? t('computers.online') : t('computers.offline')}
                </span>
              </div>
              {on ? (
                <div className="my-3 flex justify-around gap-2">
                  {now.gpu != null ? <Ring percent={now.gpu} label={t('computers.gpu')} /> : null}
                  {now.cpu != null ? <Ring percent={now.cpu} label={t('computers.cpu')} /> : null}
                  {now.memory != null ? <Ring percent={now.memory} label={t('computers.memory')} /> : null}
                </div>
              ) : (
                <p className="my-3 flex min-h-[4.75rem] flex-1 items-center justify-center text-center text-sm text-ink-muted">
                  {node.wake?.enabled ? t('computers.wakes') : t('computers.unreachable')}
                </p>
              )}
              {on ? (
                <p className="mt-auto truncate text-xs text-ink-muted">
                  {node.stepping_aside ? t('computers.steppingAside') : models.length > 0 ? formatList(models) : t('computers.idle')}
                </p>
              ) : null}
            </li>
          )
        })}
      </ul>
    </Card>
  )
}
