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

/** The note as Markdown, to paste somewhere else. */
export function noteMarkdown(note: Note, t: (key: string) => string): string {
  const parts = [`# ${note.title || t('untitled')}`]
  if (note.summary) parts.push(note.summary)
  if (note.key_points.length > 0) parts.push(`## ${t('keyPoints')}`, note.key_points.map((p) => `- ${p}`).join('\n'))
  if (note.action_items.length > 0) {
    parts.push(`## ${t('actionItems')}`, note.action_items.map((a) => `- [${a.done ? 'x' : ' '}] ${a.text}`).join('\n'))
  }
  if (note.text.trim()) parts.push(`## ${t('text')}`, note.text.trim())
  if (note.transcript?.length) parts.push(`## ${t('transcript')}`, note.transcript.map((p) => p.text).join('\n\n'))
  return parts.join('\n\n') + '\n'
}
