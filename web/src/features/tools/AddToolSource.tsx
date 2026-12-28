import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { useMemo, useState, type ReactNode } from 'react'
import { Trans, useTranslation } from 'react-i18next'
import { api } from '@/lib/api'
import type {
  MCPAddRequest,
  MCPAdded,
  MCPBundle,
  MCPField,
  MCPGalleryEntry,
  MCPImportCandidate,
  MCPNeed,
  MCPParsed,
  MCPSpec,
} from '@/types/api'
import { preopenSignInWindow } from '@/lib/desktopBridge'
import { DirectoryTab } from './DirectoryTab'
import { FinishSignIn } from './FinishSignIn'
import { lines, linesToMap, openSignIn, SOURCES_KEY, specSummary, splitArgs } from './mcpShared'
import { rovingKeyDown } from '@/lib/roving'
import { ShownError, shownError } from '@/components/ui/ShownError'
import { LoadError } from '@/components/ui/LoadError'
import { Skeleton } from '@/components/ui/Skeleton'

// The tabs, in order; each is tools:add.tabs.<id> in the catalog.
const TABS = ['gallery', 'directory', 'file', 'paste', 'apps', 'custom'] as const

type TabId = (typeof TABS)[number]

/**
 * Adding a tool source, six ways: pick one from the gallery and answer a
 * question or two, find a plugin in the MCP Registry's directory, choose a plugin's file, paste whatever a server's instructions say, bring the
 * servers set up in other apps on this computer, or fill in the form.
 */
export function AddToolSource({ onClose }: { onClose: () => void }) {
  const { t } = useTranslation('tools')
  const [tab, setTab] = useState<TabId>('gallery')
  const [done, setDone] = useState<MCPAdded | null>(null)
  return (
    <section className="card space-y-4" aria-label={t('add.title')}>
      <div className="flex flex-wrap items-start justify-between gap-2">
        <div>
          <h2 className="section-title">{t('add.title')}</h2>
          <p className="mt-1 max-w-2xl text-sm text-ink-muted">{t('add.description')}</p>
        </div>
        <button type="button" className="btn-secondary px-3 py-1.5 text-xs" onClick={onClose}>
          {t('add.close')}
        </button>
      </div>
      {done ? (
        <AddedNotice added={done} onAnother={() => setDone(null)} onClose={onClose} />
      ) : (
        <>
          <div role="tablist" className="flex flex-wrap gap-1.5" onKeyDown={rovingKeyDown}>
            {TABS.map((id) => (
              <button
                key={id}
                type="button"
                role="tab"
                aria-selected={tab === id}
                tabIndex={tab === id ? 0 : -1}
                className={tab === id ? 'btn-primary px-3 py-1.5 text-xs' : 'btn-secondary px-3 py-1.5 text-xs'}
                onClick={() => setTab(id)}
              >
                {t(`add.tabs.${id}`)}
              </button>
            ))}
          </div>
          {tab === 'gallery' && <GalleryTab onAdded={setDone} />}
          {tab === 'directory' && <DirectoryTab setup={(b) => <BundleSetup key={b.id} bundle={b} onAdded={setDone} />} />}
          {tab === 'file' && <FileTab onAdded={setDone} />}
          {tab === 'paste' && <PasteTab onAdded={setDone} />}
          {tab === 'apps' && <AppsTab onAdded={setDone} />}
          {tab === 'custom' && <CustomTab onAdded={setDone} />}
        </>
      )}
    </section>
  )
}

/** useAdd adds a source and, when the service needs a sign-in, opens it. */
function useAdd(onAdded: (added: MCPAdded) => void) {
  const queryClient = useQueryClient()
  return useMutation({
    mutationFn: async ({ body, popup }: { body: MCPAddRequest; popup?: Window | null }) => {
      try {
        const added = await api.addMCPServer(body)
        if (added.sign_in_url) openSignIn(added.sign_in_url, popup)
        else popup?.close()
        return added
      } catch (err) {
        popup?.close()
        throw err
      }
    },
    onSuccess: (added) => {
      void queryClient.invalidateQueries({ queryKey: SOURCES_KEY })
      void queryClient.invalidateQueries({ queryKey: ['tools'] })
      void queryClient.invalidateQueries({ queryKey: ['mcp-gallery'] })
      void queryClient.invalidateQueries({ queryKey: ['mcp-import'] })
      void queryClient.invalidateQueries({ queryKey: ['mcp-directory'] })
      onAdded(added)
    },
  })
}

/** Work is the message shown while a source is being added. */
function Working({ local }: { local: boolean }) {
  const { t } = useTranslation('tools')
  return (
    <p className="rounded-md bg-info/10 px-2.5 py-2 text-xs leading-relaxed text-ink" role="status">
      {local ? t('add.startingLocal') : t('add.connecting')}
    </p>
  )
}

function AddedNotice({ added, onAnother, onClose }: { added: MCPAdded; onAnother: () => void; onClose: () => void }) {
  const { t } = useTranslation('tools')
  const s = added.server
  const reads = s.tools.filter((tool) => tool.risk === 'read').length
  const changes = s.tools.length - reads
  const name = { name: <span className="font-semibold" /> }
  return (
    <div className="space-y-3" role="status">
      {added.sign_in_url ? (
        <>
          <p className="text-sm text-ink">
            <Trans t={t} i18nKey="add.needsSignIn" values={{ name: s.name }} components={name} />
          </p>
          <a className="btn-primary px-3 py-1.5 text-xs" href={added.sign_in_url} target="_blank" rel="noreferrer">
            {t('add.openSignIn')}
          </a>
          {added.paste_back && <FinishSignIn />}
        </>
      ) : (
        <p className="text-sm text-ink">
          <Trans
            t={t}
            i18nKey={s.tools.length === 0 ? 'add.readyNoTools' : changes > 0 ? 'add.readyChanges' : 'add.readyReads'}
            values={{ name: s.name, count: s.tools.length, reads, changes }}
            components={name}
          />
        </p>
      )}
      <div className="flex gap-2">
        <button type="button" className="btn-secondary px-3 py-1.5 text-xs" onClick={onAnother}>
          {t('add.another')}
        </button>
        <button type="button" className="btn-secondary px-3 py-1.5 text-xs" onClick={onClose}>
          {t('add.done')}
        </button>
      </div>
    </div>
  )
}

function GalleryTab({ onAdded }: { onAdded: (a: MCPAdded) => void }) {
  const { t } = useTranslation('tools')
  const gallery = useQuery({ queryKey: ['mcp-gallery'], queryFn: () => api.mcpGallery(), retry: false })
  const [chosen, setChosen] = useState<MCPGalleryEntry | null>(null)
  const groups = useMemo(() => {
    const out = new Map<string, MCPGalleryEntry[]>()
    for (const e of gallery.data ?? []) {
      out.set(e.category, [...(out.get(e.category) ?? []), e])
    }
    return [...out.entries()]
  }, [gallery.data])

  if (chosen) return <GallerySetup entry={chosen} onBack={() => setChosen(null)} onAdded={onAdded} />
  if (gallery.isError) return <LoadError compact error={gallery.error} onRetry={() => void gallery.refetch()} retrying={gallery.isFetching} />
  return (
    <div className="space-y-4">
      {gallery.isLoading && <Skeleton label={t('add.loadingGallery')} shape="cards" count={3} />}
      {groups.map(([category, entries]) => (
        <div key={category} className="space-y-2">
          <p className="label-caps">{category}</p>
          <div className="grid gap-2 sm:grid-cols-2 xl:grid-cols-3">
            {entries.map((e) => (
              <button key={e.id} type="button" className="selectable space-y-1.5" onClick={() => setChosen(e)}>
                <span className="flex flex-wrap items-center gap-1.5">
                  <span className="selectable-title text-sm font-semibold text-ink">{e.name}</span>
                  {e.added && <span className="status-chip bg-success/15 text-success">{t('add.added')}</span>}
                  {e.sign_in && <span className="status-chip bg-raised text-ink-muted">{t('add.signIn')}</span>}
                  {e.missing && <span className="status-chip bg-warning/15 text-warning">{t('add.needs', { runtime: e.missing })}</span>}
                </span>
                <span className="block text-xs text-ink-muted">{e.description}</span>
                <span className="block text-[11px] text-ink-faint">{e.remote ? t('add.runsWeb') : t('add.runsLocal')}</span>
              </button>
            ))}
          </div>
        </div>
      ))}
    </div>
  )
}

function GallerySetup({ entry, onBack, onAdded }: { entry: MCPGalleryEntry; onBack: () => void; onAdded: (a: MCPAdded) => void }) {
  const { t } = useTranslation('tools')
  const [values, setValues] = useState<Record<string, string>>(() =>
    Object.fromEntries(entry.fields.map((f) => [f.key, f.default ?? ''])),
  )
  const add = useAdd(onAdded)
  return (
    <form
      className="space-y-3"
      onSubmit={(ev) => {
        ev.preventDefault()
        // Open the sign-in window now, while the click still counts, so the
        // browser does not block it.
        const popup = entry.sign_in ? preopenSignInWindow() : null
        add.mutate({ body: { preset: entry.id, values }, popup })
      }}
    >
      <div>
        <button type="button" className="text-xs text-ink-muted hover:text-ink" onClick={onBack}>
          <span className="inline-block rtl:-scale-x-100" aria-hidden>
            ←
          </span>{' '}
          {t('add.backToGallery')}
        </button>
        <h3 className="mt-1 font-display text-lg font-semibold text-ink">{entry.name}</h3>
        <p className="text-sm text-ink-muted">{entry.description}</p>
        {entry.homepage && (
          <a className="text-xs text-primary hover:underline" href={entry.homepage} target="_blank" rel="noreferrer">
            {t('add.about')}
          </a>
        )}
      </div>
      {entry.missing && <MissingRuntime name={entry.missing} />}
      {entry.setup && <p className="rounded-md bg-info/10 px-2.5 py-2 text-xs leading-relaxed text-ink">{entry.setup}</p>}
      {entry.links && entry.links.length > 0 && (
        <p className="flex flex-wrap gap-x-4 gap-y-1 text-xs">
          {entry.links.map((l) => (
            <a key={l.url} className="text-primary hover:underline" href={l.url} target="_blank" rel="noreferrer">
              {l.label}
            </a>
          ))}
        </p>
      )}
      {entry.redirect_uri && <RedirectAddress value={entry.redirect_uri} />}
      {entry.shares_app && <p className="text-xs text-ink-muted">{t('add.sharesApp', { name: entry.shares_app })}</p>}
      {entry.sign_in && (
        <p className="text-xs text-ink-muted">{t('add.signInNote', { name: entry.name })}</p>
      )}
      {entry.fields.map((f) => (
        <FieldInput key={f.key} field={f} value={values[f.key] ?? ''} onChange={(v) => setValues((cur) => ({ ...cur, [f.key]: v }))} />
      ))}
      {add.isPending && <Working local={!entry.remote} />}
      {add.isError && <ShownError {...shownError(add.error)} className="text-xs text-danger" />}
      <button type="submit" className="btn-primary px-3 py-1.5 text-xs" disabled={add.isPending}>
        {add.isPending
          ? t('add.adding')
          : t(entry.sign_in ? 'add.signInAndAdd' : 'add.addName', { name: entry.name })}
      </button>
    </form>
  )
}

/** The address to register with the service, with a copy button. */
function RedirectAddress({ value }: { value: string }) {
  const { t } = useTranslation('tools')
  const [copied, setCopied] = useState(false)
  return (
    <div className="space-y-1">
      <p className="text-sm text-ink-muted">{t('add.redirectAddress')}</p>
      <div className="flex flex-wrap items-center gap-2">
        <code className="break-anywhere select-all rounded-md bg-raised px-2 py-1 text-xs text-ink">{value}</code>
        <button
          type="button"
          className="btn-secondary px-3 py-1.5 text-xs"
          onClick={() => void navigator.clipboard.writeText(value).then(() => setCopied(true))}
        >
          {t(copied ? 'add.copied' : 'add.copyAddress')}
        </button>
      </div>
    </div>
  )
}

function FieldInput({ field, value, onChange }: { field: MCPField; value: string; onChange: (v: string) => void }) {
  const { t } = useTranslation('tools')
  if (field.kind === 'switch') {
    return (
      <label className="flex items-start gap-2 text-sm">
        <input
          type="checkbox"
          className="mt-0.5"
          checked={value === 'true'}
          onChange={(e) => onChange(String(e.target.checked))}
        />
        <span>
          <span className="text-ink-muted">{field.label}</span>
          {field.help && <span className="mt-1 block text-xs text-ink-faint">{field.help}</span>}
        </span>
      </label>
    )
  }
  const label = (
    <span className="text-ink-muted">
      {field.label}
      {field.optional && <span className="text-ink-faint">{t('add.optional')}</span>}
    </span>
  )
  return (
    <label className="block text-sm">
      {label}
      {field.kind === 'folders' ? (
        <textarea
          className="field mt-1 min-h-20 w-full font-mono text-xs"
          value={value}
          spellCheck={false}
          placeholder={field.placeholder}
          onChange={(e) => onChange(e.target.value)}
        />
      ) : (
        <input
          className="field mt-1 w-full"
          type={field.secret ? 'password' : 'text'}
          inputMode={field.kind === 'number' ? 'decimal' : undefined}
          autoComplete="off"
          spellCheck={false}
          value={value}
          placeholder={field.placeholder}
          onChange={(e) => onChange(e.target.value)}
        />
      )}
      {field.help && <span className="mt-1 block text-xs text-ink-faint">{field.help}</span>}
    </label>
  )
}

const RUNTIME_HELP: Record<string, { key: string; href: string }> = {
  'Node.js': { key: 'add.installNode', href: 'https://nodejs.org' },
  uv: { key: 'add.installUv', href: 'https://docs.astral.sh/uv/' },
  Docker: { key: 'add.installDocker', href: 'https://www.docker.com/products/docker-desktop/' },
}

/** Ends a plugin's own text with a full stop, so Toskar's next sentence doesn't run into it. */
function sentence(text: string) {
  return /[.!?。！？:：]$/.test(text.trim()) ? text.trim() : `${text.trim()}.`
}

function MissingRuntime({ name }: { name: string }) {
  const { t } = useTranslation('tools')
  const help = RUNTIME_HELP[name]
  const how: ReactNode = help ? (
    <Trans
      t={t}
      i18nKey={help.key}
      components={{ go: <a className="underline" href={help.href} target="_blank" rel="noreferrer" />, code: <code /> }}
    />
  ) : (
    t('add.installGeneric', { runtime: name })
  )
  return (
    <p className="rounded-md bg-warning/10 px-2.5 py-2 text-xs leading-relaxed text-ink">
      {t('add.missing', { runtime: name })} {how}
    </p>
  )
}

/** A plugin in a file: what it says about itself first, then its settings. */
function FileTab({ onAdded }: { onAdded: (a: MCPAdded) => void }) {
  const { t, i18n } = useTranslation('tools')
  const read = useMutation({ mutationFn: (file: File) => api.readMCPBundle(file, i18n.language) })
  return (
    <div className="space-y-3">
      <label className="block text-sm">
        <span className="text-ink-muted">{t('add.file.choose')}</span>
        <input
          className="mt-1 block w-full text-sm"
          type="file"
          accept=".mcpb,.dxt"
          disabled={read.isPending}
          onChange={(e) => {
            const file = e.target.files?.[0]
            if (file) read.mutate(file)
          }}
        />
      </label>
      {read.isPending && (
        <p className="text-sm text-ink-muted" role="status">
          {t('add.reading')}
        </p>
      )}
      {read.isError && <ShownError {...shownError(read.error)} className="text-xs text-danger" />}
      {read.data && <BundleSetup key={read.data.id} bundle={read.data} onAdded={onAdded} />}
    </div>
  )
}

export function BundleSetup({ bundle, onAdded }: { bundle: MCPBundle; onAdded: (a: MCPAdded) => void }) {
  const { t } = useTranslation('tools')
  const [values, setValues] = useState<Record<string, string>>(() =>
    Object.fromEntries(bundle.fields.map((f) => [f.key, f.default ?? ''])),
  )
  const add = useAdd(onAdded)
  const sandboxed = bundle.sandbox === 'on'
  const updates = Boolean(bundle.installed)
  // Asked only when the file doesn't say what it needs. An update starts
  // from what the installed version may.
  const [reach, setReach] = useState<'' | 'none' | 'any' | 'some'>(() =>
    !bundle.reaches ? '' : bundle.reaches.length === 0 ? 'none' : bundle.reaches.join() === '*' ? 'any' : 'some',
  )
  const [addresses, setAddresses] = useState(() => (bundle.reaches ?? []).join('\n'))
  const asks = sandboxed && !bundle.network
  const chosen = reach === 'any' ? ['*'] : reach === 'some' ? lines(addresses) : []
  const undecided = asks && (reach === '' || (reach === 'some' && chosen.length === 0))
  const blank = bundle.fields.some((f) => !f.optional && !f.kept && f.kind !== 'switch' && !values[f.key]?.trim())
  return (
    <form
      className="space-y-3 rounded-lg border border-line/60 p-3"
      onSubmit={(e) => {
        e.preventDefault()
        add.mutate({ body: { bundle: bundle.id, values, ...(asks ? { network: chosen } : {}), ...(updates ? { update: true } : {}) } })
      }}
    >
      <div>
        <h3 className="font-display text-lg font-semibold text-ink">{bundle.name}</h3>
        <p className="text-xs text-ink-faint">
          {bundle.author
            ? t('add.file.versionBy', { version: bundle.version, author: bundle.author })
            : t('add.file.version', { version: bundle.version })}
        </p>
        <p className="text-xs text-ink-faint">
          {bundle.signature === 'signed'
            ? t('add.file.signed', { publisher: bundle.publisher, issuer: bundle.issuer })
            : bundle.signature === 'expired'
              ? t('add.file.signedExpired', { publisher: bundle.publisher })
              : t(bundle.signature === 'unknown' ? 'add.file.signedUnknown' : 'add.file.notSigned')}
        </p>
        {bundle.description && <p className="mt-1 text-sm text-ink-muted">{bundle.description}</p>}
        {bundle.homepage && (
          <a className="text-xs text-primary hover:underline" href={bundle.homepage} target="_blank" rel="noreferrer">
            {t('add.about')}
          </a>
        )}
      </div>
      {bundle.tools.length > 0 && (
        <div>
          <p className="label-caps">{t('add.file.tools')}</p>
          <ul className="mt-1 space-y-1 text-xs text-ink-muted">
            {bundle.tools.map((tool) => (
              <li key={tool.name}>
                <span className="font-mono text-ink">{tool.name}</span>
                {tool.description && <span className="block text-ink-faint">{tool.description}</span>}
              </li>
            ))}
          </ul>
        </div>
      )}
      {bundle.blocked && (
        <p className="rounded-md bg-warning/10 px-2.5 py-2 text-xs leading-relaxed text-ink">
          {t('add.file.blocked')} <code className="break-all">{bundle.id}</code>
        </p>
      )}
      {updates && (
        <p className="rounded-md bg-info/10 px-2.5 py-2 text-xs leading-relaxed text-ink">{t('add.file.installed', { version: bundle.installed })}</p>
      )}
      {bundle.installed_publisher && (
        <p className="rounded-md bg-warning/10 px-2.5 py-2 text-xs leading-relaxed text-ink">
          {bundle.publisher
            ? t('add.file.otherPublisher', { old: bundle.installed_publisher, new: bundle.publisher })
            : t('add.file.noPublisher', { old: bundle.installed_publisher })}
        </p>
      )}
      {bundle.installed_author && (
        <p className="rounded-md bg-warning/10 px-2.5 py-2 text-xs leading-relaxed text-ink">
          {t('add.file.otherAuthor', { old: bundle.installed_author, new: bundle.author || '—' })}
        </p>
      )}
      {sandboxed ? (
        <Permissions bundle={bundle} reachesOut={asks ? reach === 'any' || reach === 'some' : bundle.network?.length !== 0} />
      ) : (
        <p className="rounded-md bg-warning/10 px-2.5 py-2 text-xs leading-relaxed text-ink">
          {t('add.file.trust')} {bundle.sandbox === 'missing' && t('add.file.installBwrap')}
        </p>
      )}
      {bundle.missing && <MissingRuntime name={bundle.missing} />}
      {bundle.fields.map((f) => (
        <FieldInput
          key={f.key}
          field={{
            ...f,
            help: [f.help, f.kind === 'folders' && t('add.file.onePerLine'), f.kept && t('add.file.keep')].filter(Boolean).map((part) => sentence(String(part))).join(' '),
          }}
          value={values[f.key] ?? ''}
          onChange={(v) => setValues((cur) => ({ ...cur, [f.key]: v }))}
        />
      ))}
      {asks && (
        <fieldset className="space-y-1.5 text-sm">
          <legend className="text-ink-muted">{t('add.file.asks')}</legend>
          {(['none', 'some', 'any'] as const).map((r) => (
            <label key={r} className="flex items-center gap-2 text-ink">
              <input type="radio" name="plugin-reach" checked={reach === r} onChange={() => setReach(r)} />
              {t(`add.file.reach.${r}`)}
            </label>
          ))}
          {reach === 'some' && (
            <label className="block">
              <span className="text-xs text-ink-faint">{t('add.file.addressesHint')}</span>
              <textarea
                className="field mt-1 min-h-16 w-full font-mono text-xs"
                value={addresses}
                spellCheck={false}
                onChange={(e) => setAddresses(e.target.value)}
              />
            </label>
          )}
        </fieldset>
      )}
      {bundle.fields.some((f) => f.secret) && <p className="text-[11px] text-ink-faint">{t('add.secretsKept')}</p>}
      {add.isPending && <Working local />}
      {add.isError && <ShownError {...shownError(add.error)} className="text-xs text-danger" />}
      <button type="submit" className="btn-primary px-3 py-1.5 text-xs" disabled={add.isPending || blank || undecided || Boolean(bundle.blocked)}>
        {add.isPending
          ? t(updates ? 'add.file.updating' : 'add.adding')
          : t(updates ? 'add.file.update' : 'add.addName', { name: bundle.name })}
      </button>
    </form>
  )
}

/** Marks what the installed version didn't ask for. */
function NewChip() {
  const { t } = useTranslation('tools')
  return <span className="status-chip bg-warning/15 text-warning">{t('add.file.new')}</span>
}

/** What a plugin in a sandbox gets, before it is added. */
function Permissions({ bundle, reachesOut }: { bundle: MCPBundle; reachesOut: boolean }) {
  const { t } = useTranslation('tools')
  const network = bundle.network
  return (
    <div className="space-y-2 rounded-md bg-info/10 px-2.5 py-2 text-xs leading-relaxed text-ink">
      <p>{t('add.file.sandbox')}</p>
      {bundle.folders.length > 0 && (
        <div>
          <p className="font-medium">{t('add.file.folders')}</p>
          <ul className="list-disc ps-4">
            {bundle.folders.map((f) => (
              <li key={f.label}>
                {t(f.write ? 'add.file.changes' : 'add.file.reads', { name: f.label })} {f.new && <NewChip />}
              </li>
            ))}
          </ul>
        </div>
      )}
      {network && (
        <div>
          <p className="font-medium">{t('add.file.reaches')}</p>
          <ul className="list-disc ps-4">
            {network.length === 0 && <li>{t('add.file.reach.none')}</li>}
            {network.map((n) => (
              <li key={n} className="break-anywhere">
                {n === '*' ? t('add.file.reach.any') : n.startsWith('{') ? t('add.file.settingAddress', { name: n.slice(1, -1) }) : n}{' '}
                {bundle.new_network?.includes(n) && <NewChip />}
              </li>
            ))}
          </ul>
        </div>
      )}
      {bundle.folders.length > 0 && reachesOut && <p>{t('add.file.both')}</p>}
    </div>
  )
}

function PasteTab({ onAdded }: { onAdded: (a: MCPAdded) => void }) {
  const { t } = useTranslation('tools')
  const [text, setText] = useState('')
  const parse = useMutation({ mutationFn: () => api.parseMCP(text) })
  return (
    <div className="space-y-3">
      <label className="block text-sm">
        <span className="text-ink-muted">{t('add.pasteLabel')}</span>
        <textarea
          className="field mt-1 min-h-32 w-full font-mono text-xs"
          value={text}
          spellCheck={false}
          // eslint-disable-next-line i18next/no-literal-string -- an example of what to type, not prose
          placeholder={'{\n  "mcpServers": {\n    "example": { "command": "npx", "args": ["-y", "example-mcp"] }\n  }\n}\n\nor  https://mcp.example.com/mcp\nor  npx -y example-mcp'}
          onChange={(e) => {
            setText(e.target.value)
            parse.reset()
          }}
        />
      </label>
      <button
        type="button"
        className="btn-primary px-3 py-1.5 text-xs"
        disabled={!text.trim() || parse.isPending}
        onClick={() => parse.mutate()}
      >
        {parse.isPending ? t('add.reading') : t('add.read')}
      </button>
      {parse.isError && <ShownError {...shownError(parse.error)} className="text-xs text-danger" />}
      {parse.data?.map((p, i) => <ParsedServer key={`${p.spec.name}-${i}`} parsed={p} onAdded={onAdded} />)}
    </div>
  )
}

/** One server read from pasted text, with what it still needs. */
function ParsedServer({ parsed, onAdded }: { parsed: MCPParsed; onAdded: (a: MCPAdded) => void }) {
  const { t } = useTranslation('tools')
  const [name, setName] = useState(parsed.spec.name)
  const [values, setValues] = useState<Record<string, string>>({})
  const add = useAdd(onAdded)
  const local = !parsed.spec.url
  const missingValues = parsed.needs.some((n) => !values[n.key]?.trim())
  return (
    <form
      className="space-y-2 rounded-lg border border-line/60 p-3"
      onSubmit={(e) => {
        e.preventDefault()
        add.mutate({ body: { spec: { ...parsed.spec, name }, values } })
      }}
    >
      <label className="block text-sm">
        <span className="text-ink-muted">{t('add.name')}</span>
        <input className="field mt-1 w-full" value={name} onChange={(e) => setName(e.target.value)} />
      </label>
      <p className="break-anywhere font-mono text-[11px] text-ink-faint">{specSummary(parsed.spec)}</p>
      {parsed.missing && <MissingRuntime name={parsed.missing} />}
      <NeedsInputs needs={parsed.needs} values={values} setValues={setValues} />
      {add.isPending && <Working local={local} />}
      {add.isError && <ShownError {...shownError(add.error)} className="text-xs text-danger" />}
      <button type="submit" className="btn-primary px-3 py-1.5 text-xs" disabled={add.isPending || missingValues || !name.trim()}>
        {add.isPending ? t('add.adding') : name ? t('add.addName', { name }) : t('add.addIt')}
      </button>
    </form>
  )
}

function NeedsInputs({
  needs,
  values,
  setValues,
}: {
  needs: MCPNeed[]
  values: Record<string, string>
  setValues: (fn: (cur: Record<string, string>) => Record<string, string>) => void
}) {
  const { t } = useTranslation('tools')
  if (needs.length === 0) return null
  return (
    <div className="space-y-2">
      <p className="text-xs text-ink-muted">{t('add.fillIn')}</p>
      {needs.map((n) => (
        <label key={n.key} className="block text-sm">
          <span className="font-mono text-xs text-ink-muted">{n.label}</span>
          <input
            className="field mt-1 w-full"
            type={n.secret ? 'password' : 'text'}
            autoComplete="off"
            spellCheck={false}
            value={values[n.key] ?? ''}
            onChange={(e) => setValues((cur) => ({ ...cur, [n.key]: e.target.value }))}
          />
        </label>
      ))}
      {needs.some((n) => n.secret) && (
        <p className="text-[11px] text-ink-faint">{t('add.secretsKept')}</p>
      )}
    </div>
  )
}

function AppsTab({ onAdded }: { onAdded: (a: MCPAdded) => void }) {
  const { t } = useTranslation('tools')
  const found = useQuery({ queryKey: ['mcp-import'], queryFn: () => api.mcpImportCandidates(), retry: false })
  const groups = useMemo(() => {
    const out = new Map<string, MCPImportCandidate[]>()
    for (const c of found.data ?? []) out.set(c.app_name, [...(out.get(c.app_name) ?? []), c])
    return [...out.entries()]
  }, [found.data])
  if (found.isLoading) return <p className="text-sm text-ink-muted">{t('add.lookingApps')}</p>
  if (found.isError) return <LoadError compact error={found.error} onRetry={() => void found.refetch()} retrying={found.isFetching} />
  if (groups.length === 0) {
    return (
      <p className="text-sm text-ink-muted">{t('add.noneFound')}</p>
    )
  }
  return (
    <div className="space-y-4">
      <p className="text-sm text-ink-muted">{t('add.appsIntro')}</p>
      {groups.map(([app, list]) => (
        <div key={app} className="space-y-2">
          <p className="label-caps">{app}</p>
          {list.map((c) => (
            <ImportRow key={`${c.app}-${c.spec.name}`} candidate={c} onAdded={onAdded} />
          ))}
        </div>
      ))}
    </div>
  )
}

function ImportRow({ candidate, onAdded }: { candidate: MCPImportCandidate; onAdded: (a: MCPAdded) => void }) {
  const { t } = useTranslation('tools')
  const [values, setValues] = useState<Record<string, string>>({})
  const add = useAdd(onAdded)
  const needs = candidate.needs ?? []
  return (
    <div className="space-y-2 rounded-lg border border-line/60 p-3">
      <div className="flex flex-wrap items-start justify-between gap-2">
        <div className="min-w-0">
          <p className="text-sm font-medium text-ink">{candidate.spec.name}</p>
          <p className="break-anywhere font-mono text-[11px] text-ink-faint">{specSummary(candidate.spec)}</p>
        </div>
        {candidate.added ? (
          <span className="status-chip bg-success/15 text-success">{t('add.added')}</span>
        ) : (
          <button
            type="button"
            className="btn-primary shrink-0 px-3 py-1.5 text-xs"
            disabled={add.isPending || needs.some((n) => !values[n.key]?.trim())}
            onClick={() =>
              add.mutate({ body: { import: { app: candidate.app, name: candidate.spec.name }, values } })
            }
          >
            {add.isPending ? t('add.adding') : t('add.add')}
          </button>
        )}
      </div>
      {!candidate.added && candidate.missing && <MissingRuntime name={candidate.missing} />}
      {!candidate.added && <NeedsInputs needs={needs} values={values} setValues={setValues} />}
      {add.isPending && <Working local={!candidate.spec.url} />}
      {add.isError && <ShownError {...shownError(add.error)} className="text-xs text-danger" />}
    </div>
  )
}

function CustomTab({ onAdded }: { onAdded: (a: MCPAdded) => void }) {
  const { t } = useTranslation('tools')
  const [where, setWhere] = useState<'local' | 'remote'>('local')
  const [name, setName] = useState('')
  const [command, setCommand] = useState('')
  const [env, setEnv] = useState('')
  const [url, setURL] = useState('')
  const [headers, setHeaders] = useState('')
  const [clientID, setClientID] = useState('')
  const add = useAdd(onAdded)
  const ready = name.trim() && (where === 'local' ? command.trim() : url.trim())
  return (
    <form
      className="space-y-3"
      onSubmit={(e) => {
        e.preventDefault()
        let spec: MCPSpec
        if (where === 'local') {
          const [cmd, ...args] = splitArgs(command)
          spec = { name: name.trim(), command: cmd, args, env: linesToMap(env, '=') }
        } else {
          spec = { name: name.trim(), url: url.trim(), headers: linesToMap(headers, ':'), client_id: clientID.trim() || undefined }
        }
        add.mutate({ body: { spec } })
      }}
    >
      <div className="flex gap-1.5" role="radiogroup" aria-label={t('add.where')} onKeyDown={rovingKeyDown}>
        {(['local', 'remote'] as const).map((w) => (
          <button
            key={w}
            type="button"
            role="radio"
            aria-checked={where === w}
            tabIndex={where === w ? 0 : -1}
            className={where === w ? 'btn-primary px-3 py-1.5 text-xs' : 'btn-secondary px-3 py-1.5 text-xs'}
            onClick={() => setWhere(w)}
          >
            {w === 'local' ? t('add.local') : t('add.remote')}
          </button>
        ))}
      </div>
      <label className="block text-sm">
        <span className="text-ink-muted">{t('add.name')}</span>
        <input className="field mt-1 w-full" value={name} placeholder={t('add.namePlaceholder')} onChange={(e) => setName(e.target.value)} />
      </label>
      {where === 'local' ? (
        <>
          <label className="block text-sm">
            <span className="text-ink-muted">{t('add.command')}</span>
            <input
              className="field mt-1 w-full font-mono text-xs"
              value={command}
              spellCheck={false}
              // eslint-disable-next-line i18next/no-literal-string -- an example of what to type, not prose
              placeholder="npx -y @scope/some-mcp-server --flag"
              onChange={(e) => setCommand(e.target.value)}
            />
          </label>
          <label className="block text-sm">
            <span className="text-ink-muted">
              {t('add.env')}
              <span className="text-ink-faint">{t('add.envHint')}</span>
            </span>
            <textarea
              className="field mt-1 min-h-16 w-full font-mono text-xs"
              value={env}
              spellCheck={false}
              placeholder="API_KEY=…"
              onChange={(e) => setEnv(e.target.value)}
            />
          </label>
        </>
      ) : (
        <>
          <label className="block text-sm">
            <span className="text-ink-muted">{t('add.address')}</span>
            <input
              className="field mt-1 w-full font-mono text-xs"
              value={url}
              spellCheck={false}
              placeholder="https://mcp.example.com/mcp"
              onChange={(e) => setURL(e.target.value)}
            />
          </label>
          <label className="block text-sm">
            <span className="text-ink-muted">
              {t('add.headers')}
              <span className="text-ink-faint">{t('add.headersHint')}</span>
            </span>
            <textarea
              className="field mt-1 min-h-16 w-full font-mono text-xs"
              value={headers}
              spellCheck={false}
              // eslint-disable-next-line i18next/no-literal-string -- an example of what to type, not prose
              placeholder="Authorization: Bearer …"
              onChange={(e) => setHeaders(e.target.value)}
            />
          </label>
          <label className="block text-sm">
            <span className="text-ink-muted">
              {t('add.clientId')}
              <span className="text-ink-faint">{t('add.clientIdHint')}</span>
            </span>
            <input className="field mt-1 w-full" value={clientID} onChange={(e) => setClientID(e.target.value)} />
          </label>
        </>
      )}
      <p className="text-[11px] text-ink-faint">{t('add.keptHere')}</p>
      {add.isPending && <Working local={where === 'local'} />}
      {add.isError && <ShownError {...shownError(add.error)} className="text-xs text-danger" />}
      <button type="submit" className="btn-primary px-3 py-1.5 text-xs" disabled={!ready || add.isPending}>
        {add.isPending ? t('add.adding') : t('add.add')}
      </button>
    </form>
  )
}
