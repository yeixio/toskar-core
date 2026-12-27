// How a plugin's page under an answer talks to Toskar (#587): JSON-RPC over
// postMessage, as MCP Apps 2026-01-26 describes it. The page is someone
// else's code, so everything it sends is checked here.

import type { ToolPage } from '@/types/api'

export const PAGE_PROTOCOL = '2026-01-26'
/** How many calls a page may have waiting at once. */
const MAX_WAITING = 16

export interface PageHost {
  post: (message: unknown) => void
  /** What the page is told about where it's shown. */
  context: () => Record<string, unknown>
  /** Rejects with a NotAllowed when the person said no. */
  callTool: (name: string, args: Record<string, unknown>) => Promise<unknown>
  readResource: (uri: string) => Promise<unknown>
  /** Asks the person; false when they'd rather not. */
  openLink: (url: string) => Promise<boolean>
  /** Offers the page's words to the person, to send or not. */
  message: (text: string) => boolean
  resize: (height: number) => void
}

type Params = Record<string, unknown>

const isObject = (v: unknown): v is Params => typeof v === 'object' && v !== null && !Array.isArray(v)

class Refused extends Error {
  code: number
  constructor(code: number, message: string) {
    super(message)
    this.code = code
  }
}

/** A tool the person, or their settings, said no to. */
export class NotAllowed extends Error {}

/** The words of a ui/message, whose content is one block or a list. */
function textOf(content: unknown): string {
  const blocks = Array.isArray(content) ? content : [content]
  return blocks
    .map((b) => (isObject(b) && b.type === 'text' && typeof b.text === 'string' ? b.text : ''))
    .filter(Boolean)
    .join('\n')
    .trim()
}

export class PageBridge {
  private waiting = 0
  private ready = false
  private closed = false
  /** The last call of each tool: they go one after another, so one yes or no covers those that wait. */
  private readonly last = new Map<string, Promise<unknown>>()
  /** Tools that got a no, which aren't asked about again while the page is open. */
  private readonly refused = new Set<string>()

  constructor(
    private readonly page: Pick<ToolPage, 'args' | 'result'>,
    private readonly host: PageHost,
  ) {}

  /** Takes one message the page sent. */
  async receive(data: unknown): Promise<void> {
    if (this.closed || !isObject(data) || data.jsonrpc !== '2.0' || typeof data.method !== 'string') return
    const params = isObject(data.params) ? data.params : {}
    const id = data.id
    if (typeof id !== 'string' && typeof id !== 'number') {
      this.told(data.method, params)
      return
    }
    try {
      this.answer({ id, result: await this.asked(data.method, params) })
    } catch (err) {
      this.answer({
        id,
        error: { code: err instanceof Refused ? err.code : -32000, message: err instanceof Error ? err.message : 'failed' },
      })
    }
  }

  /** Tells the page that something about where it's shown changed. */
  contextChanged(change: Record<string, unknown>) {
    if (this.ready) this.notify('ui/notifications/host-context-changed', change)
  }

  /** After this nothing reaches the page, or is taken from it. */
  close() {
    this.closed = true
  }

  private answer(message: Record<string, unknown>) {
    if (!this.closed) this.host.post({ jsonrpc: '2.0', ...message })
  }

  private notify(method: string, params: Record<string, unknown>) {
    this.answer({ method, params })
  }

  private told(method: string, params: Params) {
    if (method === 'ui/notifications/initialized' && !this.ready) {
      this.ready = true
      this.notify('ui/notifications/tool-input', { arguments: this.page.args ?? {} })
      if (isObject(this.page.result)) this.notify('ui/notifications/tool-result', this.page.result)
    }
    if (method === 'ui/notifications/size-changed' && typeof params.height === 'number' && Number.isFinite(params.height)) {
      this.host.resize(params.height)
    }
  }

  private async asked(method: string, params: Params): Promise<unknown> {
    switch (method) {
      case 'ping':
        return {}
      case 'ui/initialize':
        return {
          protocolVersion: PAGE_PROTOCOL,
          hostInfo: { name: 'Toskar', version: '1' },
          hostCapabilities: { openLinks: {}, serverTools: {}, serverResources: {}, logging: {}, message: { text: {} } },
          hostContext: this.host.context(),
        }
      case 'tools/call': {
        const name = params.name
        if (typeof name !== 'string' || !name) throw new Refused(-32602, 'which tool?')
        return this.limited(() => this.inTurn(name, isObject(params.arguments) ? params.arguments : {}))
      }
      case 'resources/read': {
        const uri = params.uri
        if (typeof uri !== 'string' || !uri) throw new Refused(-32602, 'which resource?')
        return this.limited(() => this.host.readResource(uri))
      }
      case 'ui/open-link': {
        const url = webAddress(params.url)
        if (!url) throw new Refused(-32000, 'Invalid URL')
        if (!(await this.limited(() => this.host.openLink(url)))) throw new Refused(-32000, 'Link opening denied by user')
        return {}
      }
      case 'ui/message': {
        const text = textOf(params.content)
        if (!text || params.role !== 'user') throw new Refused(-32000, 'Invalid message format')
        if (!this.host.message(text.slice(0, 20000))) throw new Refused(-32000, 'Message sending denied')
        return {}
      }
      case 'ui/request-display-mode':
        return { mode: 'inline' }
      default:
        throw new Refused(-32601, `Toskar doesn't know ${method.slice(0, 100)}`)
    }
  }

  private inTurn(name: string, args: Params): Promise<unknown> {
    const run = async () => {
      if (this.closed || this.refused.has(name)) throw new Refused(-32000, 'not allowed')
      try {
        return await this.host.callTool(name, args)
      } catch (err) {
        if (err instanceof NotAllowed) this.refused.add(name)
        throw err
      }
    }
    const turn = (this.last.get(name) ?? Promise.resolve()).then(run, run)
    this.last.set(name, turn)
    return turn
  }

  private async limited<T>(run: () => Promise<T>): Promise<T> {
    if (this.waiting >= MAX_WAITING) throw new Refused(-32000, 'too many calls at once')
    this.waiting++
    try {
      return await run()
    } finally {
      this.waiting--
    }
  }
}

/** A link a page may ask to open: a website's, and nothing else. */
export function webAddress(raw: unknown): string | null {
  if (typeof raw !== 'string') return null
  try {
    const url = new URL(raw)
    return (url.protocol === 'https:' || url.protocol === 'http:') && !url.username && !url.password ? url.href : null
  } catch {
    return null
  }
}

/** Toskar's colors and type under the names pages use for them. */
export function pageStyles(root: HTMLElement): Record<string, string> {
  const css = getComputedStyle(root)
  const rgb = (name: string) => `rgb(${css.getPropertyValue(`--rgb-${name}`).trim() || '128 128 128'})`
  const out: Record<string, string> = {
    '--color-background-primary': rgb('surface'),
    '--color-background-secondary': rgb('canvas'),
    '--color-background-tertiary': rgb('raised'),
    '--color-background-inverse': rgb('ink'),
    '--color-text-primary': rgb('ink'),
    '--color-text-secondary': rgb('ink-muted'),
    '--color-text-tertiary': rgb('ink-faint'),
    '--color-text-inverse': rgb('surface'),
    '--color-border-primary': rgb('line'),
    '--color-border-secondary': rgb('line'),
    '--color-ring-primary': rgb('primary'),
    '--font-sans': 'system-ui, sans-serif',
    '--font-mono': 'ui-monospace, monospace',
    '--font-weight-normal': '400',
    '--font-weight-medium': '500',
    '--font-weight-semibold': '600',
    '--font-weight-bold': '700',
    '--font-text-xs-size': '0.75rem',
    '--font-text-sm-size': '0.875rem',
    '--font-text-md-size': '1rem',
    '--font-text-lg-size': '1.125rem',
    '--border-radius-sm': '0.25rem',
    '--border-radius-md': '0.5rem',
    '--border-radius-lg': '0.75rem',
    '--border-radius-full': '9999px',
    '--border-width-regular': '1px',
  }
  for (const tone of ['info', 'danger', 'success', 'warning']) out[`--color-text-${tone}`] = rgb(tone)
  return out
}
