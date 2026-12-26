import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { act, fireEvent, render, screen, waitFor } from '@testing-library/react'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { applyLanguage } from '@/i18n'
import { api } from '@/lib/api'
import type { ToolPage } from '@/types/api'
import { AnswerPages } from './AnswerPages'
import { NotAllowed, PageBridge, webAddress, type PageHost } from './pageBridge'

const page: ToolPage = {
  id: 'p1',
  source: 'Maps',
  tool: 'show_map',
  title: 'Show map',
  args: { city: 'Oslo' },
  result: { content: [], structuredContent: { city: 'Oslo' } },
  frame: '/api/v1/page-frames/abc',
}

function bridge(over: Partial<PageHost> = {}) {
  const sent: Record<string, unknown>[] = []
  const host: PageHost = {
    post: (m) => sent.push(m as Record<string, unknown>),
    context: () => ({ theme: 'dark' }),
    callTool: async () => ({ content: [] }),
    readResource: async () => ({ contents: [] }),
    openLink: async () => true,
    message: () => true,
    resize: () => {},
    ...over,
  }
  const b = new PageBridge(page, host)
  const ask = async (id: number, method: string, params?: unknown) => {
    await b.receive({ jsonrpc: '2.0', id, method, params })
    return sent.find((m) => m.id === id)
  }
  return { b, sent, ask }
}

describe('PageBridge (#587)', () => {
  it('starts a page and tells it what its tool was asked and answered', async () => {
    const { b, sent, ask } = bridge()
    const hello = await ask(1, 'ui/initialize', { protocolVersion: '2026-01-26' })
    expect(hello?.result).toMatchObject({ protocolVersion: '2026-01-26', hostInfo: { name: 'Toskar' }, hostContext: { theme: 'dark' } })
    b.contextChanged({ theme: 'light' })
    expect(sent).toHaveLength(1)
    await b.receive({ jsonrpc: '2.0', method: 'ui/notifications/initialized' })
    await b.receive({ jsonrpc: '2.0', method: 'ui/notifications/initialized' })
    expect(sent.slice(1)).toEqual([
      { jsonrpc: '2.0', method: 'ui/notifications/tool-input', params: { arguments: { city: 'Oslo' } } },
      { jsonrpc: '2.0', method: 'ui/notifications/tool-result', params: page.result },
    ])
    b.contextChanged({ theme: 'light' })
    expect(sent[3]).toEqual({ jsonrpc: '2.0', method: 'ui/notifications/host-context-changed', params: { theme: 'light' } })
  })

  it('answers what it knows, and refuses the rest', async () => {
    const callTool = vi.fn().mockResolvedValue({ content: [{ type: 'text', text: 'zoomed' }] })
    const said: string[] = []
    const { b, sent, ask } = bridge({ callTool, message: (text) => Boolean(said.push(text)) })
    expect((await ask(1, 'tools/call', { name: 'zoom', arguments: { by: 2 } }))?.result).toEqual({ content: [{ type: 'text', text: 'zoomed' }] })
    expect(callTool).toHaveBeenCalledWith('zoom', { by: 2 })
    expect((await ask(2, 'ui/message', { role: 'user', content: { type: 'text', text: 'Zoom to Bergen' } }))?.result).toEqual({})
    expect(said).toEqual(['Zoom to Bergen'])
    expect((await ask(3, 'ui/message', { role: 'assistant', content: [{ type: 'text', text: 'x' }] }))?.error).toBeTruthy()
    expect((await ask(4, 'ui/open-link', { url: 'javascript:alert(1)' }))?.error).toMatchObject({ message: 'Invalid URL' })
    expect((await ask(5, 'ui/request-display-mode', { mode: 'fullscreen' }))?.result).toEqual({ mode: 'inline' })
    expect((await ask(6, 'sampling/createMessage'))?.error).toMatchObject({ code: -32601 })
    const before = sent.length
    for (const odd of [null, 'hi', 7, [], { method: 'ping', id: 9 }, { jsonrpc: '2.0', id: 9 }]) await b.receive(odd)
    b.close()
    await ask(10, 'ping')
    expect(sent).toHaveLength(before)
  })

  it('takes only so many calls at once, and runs a tool once at a time', async () => {
    const release: (() => void)[] = []
    const { sent, ask } = bridge({ callTool: () => new Promise((resolve) => release.push(() => resolve({}))) })
    const all = Array.from({ length: 17 }, (_, i) => ask(i + 1, 'tools/call', { name: 'zoom' }))
    await waitFor(() => expect(sent).toHaveLength(1))
    expect(sent[0]).toMatchObject({ id: 17, error: { message: 'too many calls at once' } })
    for (let i = 0; i < 16; i++) {
      await waitFor(() => expect(release).toHaveLength(i + 1))
      release[i]()
    }
    await Promise.all(all)
    expect(sent).toHaveLength(17)
  })

  it('asks no more about a tool that got a no', async () => {
    const callTool = vi.fn().mockRejectedValue(new NotAllowed('no'))
    const { ask } = bridge({ callTool })
    const both = await Promise.all([ask(1, 'tools/call', { name: 'zoom' }), ask(2, 'tools/call', { name: 'zoom' })])
    expect(both.every((m) => m?.error)).toBe(true)
    expect((await ask(3, 'tools/call', { name: 'zoom' }))?.error).toBeTruthy()
    expect(callTool).toHaveBeenCalledTimes(1)
  })

  it('opens only websites', () => {
    expect(webAddress('https://example.com/a')).toBe('https://example.com/a')
    for (const bad of ['file:///etc/passwd', 'data:text/html,x', '/chat', 'https://me:pw@example.com', 7]) expect(webAddress(bad)).toBeNull()
  })
})

describe('AnswerPages (#587)', () => {
  beforeEach(async () => {
    await applyLanguage('en')
  })
  afterEach(() => vi.restoreAllMocks())

  const show = (newest: boolean, onMessage = vi.fn(() => true)) => {
    render(
      <QueryClientProvider client={new QueryClient()}>
        <AnswerPages conversationId="c1" pages={[{ id: 'p1', title: 'Show map', source: 'Maps' }]} newest={newest} onMessage={onMessage} />
      </QueryClientProvider>,
    )
    return onMessage
  }

  it("shows the newest answer's page in a frame kept apart, and an older one's when asked", async () => {
    const get = vi.spyOn(api, 'toolPage').mockResolvedValue(page)
    show(false)
    expect(get).not.toHaveBeenCalled()
    fireEvent.click(screen.getByRole('button', { name: 'Show page' }))
    const frame = await screen.findByTitle('Show map, from Maps')
    expect(frame).toHaveAttribute('src', '/api/v1/page-frames/abc')
    expect(frame).toHaveAttribute('sandbox', 'allow-scripts allow-forms')
    fireEvent.click(screen.getByRole('button', { name: 'Hide page' }))
    expect(screen.queryByTitle('Show map, from Maps')).not.toBeInTheDocument()
  })

  it('listens to its own frame only, and asks before a link', async () => {
    vi.spyOn(api, 'toolPage').mockResolvedValue(page)
    const open = vi.spyOn(window, 'open').mockReturnValue(null)
    const onMessage = show(true)
    const frame = (await screen.findByTitle('Show map, from Maps')) as HTMLIFrameElement
    const say = (source: Window | null, method: string, params: unknown) =>
      act(async () => {
        window.dispatchEvent(new MessageEvent('message', { source, data: { jsonrpc: '2.0', id: 1, method, params } }))
      })
    const words = { role: 'user', content: { type: 'text', text: 'Zoom to Bergen' } }
    await say(window, 'ui/message', words)
    expect(onMessage).not.toHaveBeenCalled()
    await say(frame.contentWindow, 'ui/message', words)
    expect(onMessage).toHaveBeenCalledWith('Zoom to Bergen')

    await say(frame.contentWindow, 'ui/open-link', { url: 'https://example.com/oslo' })
    expect(screen.getByRole('alertdialog')).toHaveTextContent('https://example.com/oslo')
    expect(open).not.toHaveBeenCalled()
    fireEvent.click(screen.getByRole('button', { name: 'Open' }))
    expect(open).toHaveBeenCalledWith('https://example.com/oslo', '_blank', 'noopener,noreferrer')
    expect(screen.queryByRole('alertdialog')).not.toBeInTheDocument()
  })

  it("says when a page can't be shown", async () => {
    vi.spyOn(api, 'toolPage').mockResolvedValue(null)
    show(true)
    expect(await screen.findByText("This page isn't available anymore.")).toBeInTheDocument()
  })
})
