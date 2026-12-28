import { keepPreviousData, useInfiniteQuery, useMutation } from '@tanstack/react-query'
import { useDeferredValue, useState, type ReactNode } from 'react'
import { useTranslation } from 'react-i18next'
import { api } from '@/lib/api'
import type { DirectoryPlugin, MCPBundle } from '@/types/api'
import { LoadError } from '@/components/ui/LoadError'
import { ShownError, shownError } from '@/components/ui/ShownError'
import { Skeleton } from '@/components/ui/Skeleton'

const PAGE = 30

/**
 * The plugins of the Official MCP Registry (#587). Choosing one shows who
 * lists it; downloading it then shows the same page a plugin's file does,
 * which setup renders, before anything of it runs.
 */
export function DirectoryTab({ setup }: { setup: (bundle: MCPBundle) => ReactNode }) {
  const { t, i18n } = useTranslation('tools')
  const [query, setQuery] = useState('')
  const q = useDeferredValue(query.trim())
  const [chosen, setChosen] = useState<DirectoryPlugin | null>(null)
  const found = useInfiniteQuery({
    queryKey: ['mcp-directory', q],
    queryFn: ({ pageParam }) => api.pluginDirectory(q, pageParam),
    initialPageParam: 0,
    getNextPageParam: (last, pages) => (pages.length * PAGE < last.total ? pages.length * PAGE : undefined),
    placeholderData: keepPreviousData,
    retry: false,
  })
  const number = (n: number) => n.toLocaleString(i18n.language)

  if (chosen) return <Listed plugin={chosen} number={number} setup={setup} onBack={() => setChosen(null)} />
  const pages = found.data?.pages ?? []
  const plugins = pages.flatMap((p) => p.plugins)
  return (
    <div className="space-y-3">
      <p className="max-w-2xl text-sm text-ink-muted">{t('add.directory.source')}</p>
      <label className="block text-sm">
        <span className="text-ink-muted">{t('add.directory.search')}</span>
        <input
          type="search"
          className="field mt-1 w-full"
          value={query}
          autoComplete="off"
          spellCheck={false}
          onChange={(e) => setQuery(e.target.value)}
        />
      </label>
      {found.isLoading && <Skeleton label={t('add.directory.loading')} shape="cards" count={3} />}
      {found.isError && plugins.length === 0 && (
        <div>
          <LoadError compact error={found.error} onRetry={() => void found.refetch()} retrying={found.isFetching} />
          <ShownError {...shownError(found.error)} className="mt-1 text-xs text-danger" />
        </div>
      )}
      {found.data && (
        <p className="text-xs text-ink-faint" role="status">
          {pages[0].total === 0 ? t('add.directory.none') : t('add.directory.found', { number: number(pages[0].total) })}
          {pages[0].stale && ` ${t('add.directory.stale')}`}
        </p>
      )}
      <div className="grid gap-2 sm:grid-cols-2 xl:grid-cols-3">
        {plugins.map((p) => (
          <button key={p.name} type="button" className="selectable space-y-1.5" onClick={() => setChosen(p)}>
            <span className="flex flex-wrap items-center gap-1.5">
              <span className="selectable-title break-anywhere text-sm font-semibold text-ink">{p.title}</span>
              <Chips plugin={p} />
            </span>
            <span className="break-anywhere block text-xs text-ink-muted">{p.description}</span>
            <span className="break-anywhere block text-[11px] text-ink-faint">{p.name}</span>
            {p.downloads ? (
              <span className="block text-[11px] text-ink-faint">{t('add.directory.downloads', { number: number(p.downloads) })}</span>
            ) : null}
          </button>
        ))}
      </div>
      {found.hasNextPage && (
        <button
          type="button"
          className="btn-secondary px-3 py-1.5 text-xs"
          disabled={found.isFetchingNextPage}
          onClick={() => void found.fetchNextPage()}
        >
          {t('add.directory.more')}
        </button>
      )}
    </div>
  )
}

function Chips({ plugin }: { plugin: DirectoryPlugin }) {
  const { t } = useTranslation('tools')
  return (
    <>
      {plugin.reviewed && <span className="status-chip bg-info/15 text-info">{t('add.directory.reviewed')}</span>}
      {plugin.installed && <span className="status-chip bg-success/15 text-success">{t('add.added')}</span>}
    </>
  )
}

function Listed({
  plugin,
  number,
  setup,
  onBack,
}: {
  plugin: DirectoryPlugin
  number: (n: number) => string
  setup: (bundle: MCPBundle) => ReactNode
  onBack: () => void
}) {
  const { t, i18n } = useTranslation('tools')
  const read = useMutation({ mutationFn: () => api.readListedPlugin(plugin.name, i18n.language) })
  return (
    <div className="space-y-3">
      <div>
        <button type="button" className="text-xs text-ink-muted hover:text-ink" onClick={onBack}>
          <span className="inline-block rtl:-scale-x-100" aria-hidden>
            ←
          </span>{' '}
          {t('add.directory.back')}
        </button>
        <h3 className="break-anywhere mt-1 flex flex-wrap items-center gap-1.5 font-display text-lg font-semibold text-ink">
          {plugin.title}
          <Chips plugin={plugin} />
        </h3>
        <p className="break-anywhere text-sm text-ink-muted">{plugin.description}</p>
        <p className="break-anywhere mt-1 text-xs text-ink-faint">
          {plugin.name} · {t('add.file.version', { version: plugin.version })}
          {plugin.downloads ? ` · ${t('add.directory.downloads', { number: number(plugin.downloads) })}` : ''}
        </p>
        <p className="mt-1 flex flex-wrap gap-x-4 gap-y-1 text-xs">
          {plugin.website && (
            <a className="text-primary hover:underline" href={plugin.website} target="_blank" rel="noreferrer">
              {t('add.directory.website')}
            </a>
          )}
          {plugin.repository && (
            <a className="text-primary hover:underline" href={plugin.repository} target="_blank" rel="noreferrer">
              {t('add.directory.code')}
            </a>
          )}
        </p>
      </div>
      {read.data ? (
        setup(read.data)
      ) : (
        <>
          <p className="text-xs text-ink-muted">{t('add.directory.next')}</p>
          {read.isPending && (
            <p className="text-sm text-ink-muted" role="status">
              {t('add.directory.downloading')}
            </p>
          )}
          {read.isError && <ShownError {...shownError(read.error)} className="text-xs text-danger" />}
          <button type="button" className="btn-primary px-3 py-1.5 text-xs" disabled={read.isPending} onClick={() => read.mutate()}>
            {t('add.directory.download')}
          </button>
        </>
      )}
    </div>
  )
}
