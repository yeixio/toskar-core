import { useState } from 'react'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { Trans, useTranslation } from 'react-i18next'
import { Link } from 'react-router-dom'
import i18n from '@/i18n'
import { api } from '@/lib/api'
import type { Connector, ConnectorHelper } from '@/types/api'
import { ShownError, shownOr, type Shown } from '@/components/ui/ShownError'
import { LoadError } from '@/components/ui/LoadError'
import { Skeleton } from '@/components/ui/Skeleton'
import { CameraMotions } from './CameraMotions'
import { ReolinkCameras } from './ReolinkCameras'
import { ServiceForm } from './ServiceForm'

const KEY = ['connectors'] as const

/**
 * Connected services (spec §32): GitHub, Home Assistant, and so on. Tokens
 * are sent once to this computer's Yggdrasil service and stored outside the
 * database. They are never shown again or given to a model; tools use them
 * when they run.
 */
export function ConnectedServices() {
  const { t } = useTranslation('services')
  const query = useQuery({
    queryKey: KEY,
    queryFn: () => api.listConnectors(),
    retry: false,
    // While Toskar installs a connection's program, show when it's done.
    refetchInterval: (q) => (q.state.data?.some((s) => s.helper?.state === 'installing') ? 2000 : false),
  })
  const services = query.data ?? []
  return (
    <section className="card space-y-4">
      <div>
        <h2 className="section-title">{t('title')}</h2>
        <p className="mt-1 text-sm text-ink-muted">{t('description')}</p>
      </div>
      {query.isLoading && <Skeleton label={t('title')} shape="rows" count={2} />}
      {query.isError && <LoadError compact error={query.error} onRetry={() => void query.refetch()} retrying={query.isFetching} />}
      {services.map((service) => (
        <ServiceRow key={service.id} service={service} />
      ))}
    </section>
  )
}

function ServiceRow({ service }: { service: Connector }) {
  const { t } = useTranslation('services')
  const queryClient = useQueryClient()
  const [editing, setEditing] = useState(false)
  const [error, setError] = useState<Shown | null>(null)
  const refresh = () => queryClient.invalidateQueries({ queryKey: KEY })

  const check = useMutation({
    mutationFn: () => api.checkConnector(service.id),
    onSettled: () => void refresh(),
    onError: (err) => setError(shownOr(err, i18n.t('services:generic'))),
  })
  const disconnect = useMutation({
    mutationFn: () => api.disconnectService(service.id),
    onSuccess: () => {
      setError(null)
      void refresh()
    },
    onError: (err) => setError(shownOr(err, i18n.t('services:generic'))),
  })

  const statusLine = service.connected
    ? service.status === 'error'
      ? t('needsAttention', { error: service.error ?? t('lastCheckFailed') })
      : t('connectedAs', { account: service.account || service.name })
    : t('notConnected')

  return (
    <div className="rounded-lg border border-line/60 p-3">
      <div className="flex flex-wrap items-start justify-between gap-2">
        <div className="min-w-0">
          <p className="text-sm font-medium text-ink">{service.name}</p>
          <p className="text-xs text-ink-muted">{service.description}</p>
          <p className={['mt-1 text-xs', service.status === 'error' ? 'text-danger' : 'text-ink-faint'].join(' ')}>
            {statusLine}
          </p>
        </div>
        <div className="flex shrink-0 gap-2">
          {service.connected && !editing && (
            <>
              <button type="button" className="btn-secondary px-3 py-1.5 text-xs" disabled={check.isPending} onClick={() => check.mutate()}>
                {check.isPending ? t('checking') : t('check')}
              </button>
              <button type="button" className="btn-secondary px-3 py-1.5 text-xs" onClick={() => setEditing(true)}>
                {t('change')}
              </button>
              <button
                type="button"
                className="btn-secondary px-3 py-1.5 text-xs"
                disabled={disconnect.isPending}
                onClick={() => {
                  if (!service.cameras?.length || window.confirm(t('confirmDisconnectCameras'))) disconnect.mutate()
                }}
              >
                {t('disconnect')}
              </button>
            </>
          )}
          {!service.connected && !editing && (
            <button type="button" className="btn-primary px-3 py-1.5 text-xs" aria-label={t('connectService', { name: service.name })} onClick={() => setEditing(true)}>
              {t('connect')}
            </button>
          )}
        </div>
      </div>

      {editing && (
        <ServiceForm
          id={service.id}
          note={service.scopes}
          fields={service.fields}
          stored={service.values}
          submitLabel={service.connected ? t('save') : t('connect')}
          submit={(values) => api.connectService(service.id, values)}
          onDone={() => {
            setEditing(false)
            setError(null)
            void refresh()
          }}
          onCancel={() => setEditing(false)}
        />
      )}
      {error && <ShownError {...error} className="mt-2 text-xs text-danger" />}
      {service.connected && service.helper && <HelperRow serviceId={service.id} helper={service.helper} />}
      {service.connected && service.id === 'reolink' && (
        <>
          <ReolinkCameras service={service} />
          <CameraMotions />
        </>
      )}
      {/* A connected doorbell leads to answering the door (#1341). */}
      {service.connected && service.id === 'reolink' && (
        <Link to="/automations?idea=door" className="mt-2 inline-block text-xs font-medium text-primary underline-offset-2 hover:underline">
          {t('doorbellAutomation')}
        </Link>
      )}
      {/* Its cameras' switches for telling about animals (#1508). */}
      {service.connected && (service.id === 'reolink' || service.id === 'frigate') && (
        <Link to="/automations" className="ms-4 mt-2 inline-block text-xs font-medium text-primary underline-offset-2 hover:underline">
          {t('animalAlerts')}
        </Link>
      )}
      {service.connected && service.tools.length > 0 && (
        <p className="mt-2 text-xs text-ink-faint">
          {t('tools', {
            tools: service.tools
              .map((tool) => (tool.default_policy === 'ask' ? t('asksFirst', { name: tool.name }) : tool.name))
              .join(', '),
          })}
        </p>
      )}
    </div>
  )
}

/**
 * The program a connection runs on this computer, such as a Reolink
 * camera's reolink-cli: Toskar installs and updates its own copy, and
 * offers to fix one that can't work (#1559).
 */
function HelperRow({ serviceId, helper }: { serviceId: string; helper: ConnectorHelper }) {
  const { t } = useTranslation('services')
  const queryClient = useQueryClient()
  const [error, setError] = useState<Shown | null>(null)
  const install = useMutation({
    mutationFn: () => api.installConnectorHelper(serviceId),
    onSuccess: () => setError(null),
    onError: (err) => setError(shownOr(err, i18n.t('services:generic'))),
    onSettled: () => void queryClient.invalidateQueries({ queryKey: KEY }),
  })
  const working = install.isPending || helper.state === 'installing'
  const needsFix = helper.state === 'missing' || helper.state === 'outdated'
  const gateway =
    helper.gateway === 'running'
      ? t('helperGatewayRunning')
      : helper.gateway === 'stopped'
        ? t('helperGatewayStopped')
        : helper.gateway === 'remote'
          ? t('helperGatewayRemote')
          : helper.gateway === 'unreachable'
            ? t('helperGatewayUnreachable')
            : ''
  const label =
    helper.state === 'outdated'
      ? t('helperUpdate', { version: helper.latest })
      : helper.path
        ? t('helperFix')
        : t('helperInstall')
  return (
    <div className="mt-2 space-y-1 text-xs" data-testid="connector-helper">
      {working ? (
        <p className="text-ink-muted" role="status">
          {t('helperInstalling')}
        </p>
      ) : helper.state === 'ok' ? (
        <p className="text-ink-faint">
          {helper.managed ? t('helperManaged', { version: helper.version }) : t('helperByHand', { path: helper.path })}
          {gateway && ` ${gateway}`}
        </p>
      ) : (
        helper.problem && <p className={helper.state === 'outdated' ? 'text-ink-muted' : 'text-danger'}>{helper.problem}</p>
      )}
      {needsFix && helper.can_install && !working && (
        <div className="space-y-1">
          <button type="button" className="btn-primary px-3 py-1.5 text-xs" onClick={() => install.mutate()}>
            {label}
          </button>
          <p className="text-ink-faint">
            <Trans
              t={t}
              i18nKey="helperLicense"
              values={{ version: helper.latest }}
              components={{ a: <a href={helper.license} target="_blank" rel="noreferrer" className="underline" /> }}
            />
          </p>
        </div>
      )}
      {error && <ShownError {...error} className="text-danger" />}
    </div>
  )
}
