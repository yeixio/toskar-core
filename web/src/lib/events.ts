import { CLIENT_CONTRACT, CLIENT_CONTRACT_HEADER, getApiBase, storedApiKey } from '@/lib/api'
import { hasEventRelay, onRelayedEvent } from '@/lib/desktopBridge'
import type { YggdrasilEvent } from '@/types/api'

export interface EventSubscriptionOptions {
  onEvent: (event: YggdrasilEvent) => void
  onError?: (error: Event) => void
  onOpen?: () => void
}

function parseEventData(raw: string): YggdrasilEvent | null {
  try {
    return JSON.parse(raw) as YggdrasilEvent
  } catch {
    return null
  }
}

export const KNOWN_EVENT_TYPES = [
  'chat.token',
  'chat.complete',
  'chat.links_checked',
  'chat.error',
  'model.download.started',
  'model.download.progress',
  'model.download.completed',
  'model.download.failed',
  'model.load.started',
  'model.load.completed',
  'model.unloaded',
  'orchestration.role',
  'orchestration.final',
  'scheduler.placement',
  'agent.started',
  'agent.completed',
  'tool.requested',
  'tool.started',
  // How far a picture or clip has got (#706).
  'tool.progress',
  'tool.completed',
  'tool.failed',
  // What a task's command is writing, and a question answered in any app (#1017).
  'tool.output',
  'tool.decided',
  'tool.parsed',
  'chat.model_routed',
  'chat.lookup',
  'chat.stopped',
  'chat.making_file',
  'chat.making_media',
  // A sleeping computer being woken to answer (#1362).
  'chat.waking',
  // The turn waits for its model instead of using another one.
  'chat.waiting_for_model',
  // A long turn compacting earlier messages first (#342).
  'chat.compacting',
  // A reasoning model thinking before it answers (#701).
  'chat.reasoning',
  'plan.created',
  'plan.step',
  'chat.verifying',
  'task.created',
  'task.started',
  'task.completed',
  'task.failed',
  'automation.started',
  'automation.completed',
  'automation.failed',
  'node.discovered',
  'node.paired',
  'node.online',
  'node.offline',
  'training.job',
  'training.eval',
  'training.deployed',
  'knowledge.retrieved',
  'memory.saved',
  // Memories learned from a chat, after its reply (#1371).
  'memory.learned',
  'memory.deleted',
  'chat.summarized',
  'notification.created',
  // A note was written out or summarized further.
  'note.changed',
  'work.waiting',
  // A swarm's agents at work (#1135).
  'swarm.started',
  'swarm.agent.started',
  'swarm.agent.progress',
  'swarm.agent.finished',
  'swarm.merging',
  'swarm.finished',
  'swarm.note',
] as const

export function subscribeEvents({
  onEvent,
  onError,
  onOpen,
}: EventSubscriptionOptions): () => void {
  // In the desktop app the shell relays the events, which works on Windows,
  // where a stream read through the app arrives only when it ends.
  if (hasEventRelay()) {
    const unsubscribe = onRelayedEvent((json) => {
      const event = parseEventData(json)
      if (event) onEvent(event)
    })
    onOpen?.()
    return unsubscribe
  }

  // jsdom / older runtimes may not provide EventSource.
  if (typeof EventSource === 'undefined') {
    return () => {}
  }

  const url = `${getApiBase()}/api/v1/events`
  const key = storedApiKey()
  if (key) {
    return subscribeEventsWithBearer(url, key, { onEvent, onError, onOpen })
  }
  const source = new EventSource(url)

  source.onopen = () => {
    onOpen?.()
  }

  source.onmessage = (message) => {
    const event = parseEventData(message.data)
    if (event) {
      onEvent(event)
    }
  }

  for (const type of KNOWN_EVENT_TYPES) {
    source.addEventListener(type, (message) => {
      const eventMessage = message as MessageEvent<string>
      const event = parseEventData(eventMessage.data)
      if (event) {
        onEvent(event)
      }
    })
  }

  source.onerror = (error) => {
    onError?.(error)
  }

  return () => {
    source.close()
  }
}

function subscribeEventsWithBearer(
  url: string,
  key: string,
  { onEvent, onError, onOpen }: EventSubscriptionOptions,
): () => void {
  const controller = new AbortController()
  void (async () => {
    try {
      const response = await fetch(url, {
        headers: {
          Accept: 'text/event-stream',
          Authorization: `Bearer ${key}`,
          [CLIENT_CONTRACT_HEADER]: CLIENT_CONTRACT,
        },
        signal: controller.signal,
      })
      if (!response.ok || !response.body) {
        onError?.(new Event('error'))
        return
      }
      onOpen?.()
      const reader = response.body.getReader()
      const decoder = new TextDecoder()
      let buffer = ''
      while (!controller.signal.aborted) {
        const { done, value } = await reader.read()
        if (done) break
        buffer += decoder.decode(value, { stream: true })
        const frames = buffer.split('\n\n')
        buffer = frames.pop() ?? ''
        for (const frame of frames) {
          const data = frame
            .split('\n')
            .filter((line) => line.startsWith('data:'))
            .map((line) => line.slice(5).trimStart())
            .join('\n')
          if (!data) continue
          const event = parseEventData(data)
          if (event) onEvent(event)
        }
      }
    } catch {
      if (!controller.signal.aborted) onError?.(new Event('error'))
    }
  })()
  return () => controller.abort()
}
