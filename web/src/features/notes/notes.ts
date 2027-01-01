import { useQueryClient } from '@tanstack/react-query'
import { useEffect } from 'react'
import { subscribeEvents } from '@/lib/events'
import type { Note } from '@/types/api'

/** Whether the computer is still writing the note out or summing it up. */
export function working(note: Note): boolean {
  return note.status === 'waiting' || note.status === 'transcribing' || note.status === 'summarizing'
}

/** Reads the notes again when the computer has got further with one. */
export function useNoteEvents() {
  const queryClient = useQueryClient()
  useEffect(
    () =>
      subscribeEvents({
        onEvent: (event) => {
          if (event.type === 'note.changed') void queryClient.invalidateQueries({ queryKey: ['notes'] })
        },
      }),
    [queryClient],
  )
}

type Translate = (key: string, values?: Record<string, unknown>) => string

/** What a speaker is called, and '' when who it is isn't known. */
export function speakerName(note: Note, speaker: number | undefined, t: Translate): string {
  if (!speaker || speaker > (note.speakers?.length ?? 0)) return ''
  return note.speakers?.[speaker - 1] || t('speaker', { number: speaker })
}

/** The note as Markdown, to paste somewhere else. */
export function noteMarkdown(note: Note, t: Translate): string {
  const parts = [`# ${note.title || t('untitled')}`]
  if (note.summary) parts.push(note.summary)
  if (note.key_points.length > 0) parts.push(`## ${t('keyPoints')}`, note.key_points.map((p) => `- ${p}`).join('\n'))
  if (note.action_items.length > 0) {
    parts.push(`## ${t('actionItems')}`, note.action_items.map((a) => `- [${a.done ? 'x' : ' '}] ${a.text}`).join('\n'))
  }
  if (note.text.trim()) parts.push(`## ${t('text')}`, note.text.trim())
  if (note.transcript?.length) parts.push(`## ${t('transcript')}`, note.transcript.map((p) => [speakerName(note, p.speaker, t), p.text].filter(Boolean).join(': ')).join('\n\n'))
  return parts.join('\n\n') + '\n'
}
