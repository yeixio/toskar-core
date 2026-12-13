import { renderToStaticMarkup } from 'react-dom/server'
import ReactMarkdown from 'react-markdown'
import remarkGfm from 'remark-gfm'
import type { Conversation, Message } from '@/types/api'

/**
 * A chat as a page to print or save as PDF (#1585): the print dialog's
 * Save as PDF makes the file, so nothing leaves the computer and every
 * language's letters print as they show.
 */
export function chatPrintHTML(
  chat: Pick<Conversation, 'title' | 'created_at'>,
  messages: Message[],
  labels: { you: string; toskar: string; sources: string },
): string {
  const title = chat.title || 'Chat'
  const body = renderToStaticMarkup(
    <main>
      <h1>{title}</h1>
      <p className="date">{new Date(chat.created_at).toLocaleDateString()}</p>
      {messages
        .filter((m) => m.role === 'user' || m.role === 'assistant')
        .map((m) => (
          <section key={m.id} className={m.role}>
            <h2>{m.role === 'user' ? labels.you : labels.toskar}</h2>
            <ReactMarkdown remarkPlugins={[remarkGfm]}>{m.content.trim()}</ReactMarkdown>
            {(m.meta?.sources ?? []).length > 0 ? (
              <ol className="sources" aria-label={labels.sources}>
                {(m.meta?.sources ?? []).map((s, i) => (
                  <li key={i}>{s.url ? <a href={s.url}>{s.title || s.url}</a> : s.title}</li>
                ))}
              </ol>
            ) : null}
          </section>
        ))}
    </main>,
  )
  const css = `body{font:14px/1.5 system-ui,sans-serif;color:#111;margin:2rem}h1{font-size:1.5rem;margin:0}.date{color:#666;margin:.25rem 0 1.5rem}
section{break-inside:auto;margin:0 0 1.25rem}h2{font-size:.85rem;text-transform:uppercase;letter-spacing:.04em;color:#555;margin:0 0 .25rem}
section.user{padding:.5rem .75rem;background:#f3f3f3;border-radius:6px}pre{white-space:pre-wrap;background:#f6f6f6;padding:.5rem;border-radius:4px}
table{border-collapse:collapse}td,th{border:1px solid #ccc;padding:.25rem .5rem}.sources{font-size:.8rem;color:#444}a{color:#0645ad}`
  const esc = title.replace(/[&<>"]/g, (c) => ({ '&': '&amp;', '<': '&lt;', '>': '&gt;', '"': '&quot;' })[c] as string)
  return `<!doctype html><html><head><meta charset="utf-8"><title>${esc}</title><style>${css}</style></head><body>${body}</body></html>`
}

/** Opens the print dialog for html, from a frame no one sees. */
export function printHTML(html: string): void {
  const frame = document.createElement('iframe')
  frame.setAttribute('aria-hidden', 'true')
  frame.style.position = 'fixed'
  frame.style.width = '0'
  frame.style.height = '0'
  frame.style.border = '0'
  frame.srcdoc = html
  frame.onload = () => {
    frame.contentWindow?.focus()
    frame.contentWindow?.print()
    setTimeout(() => frame.remove(), 60_000)
  }
  document.body.appendChild(frame)
}
