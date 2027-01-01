import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { act, fireEvent, render, screen, waitFor, within } from '@testing-library/react'
import { MemoryRouter, Route, Routes, useLocation } from 'react-router-dom'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { api } from '@/lib/api'
import type { Note } from '@/types/api'
import { NotePage } from './NotePage'
import { NotesPage } from './NotesPage'
import { noteMarkdown } from './notes'
import { discardRecording } from './recorder'

vi.mock('@/lib/events', () => ({ subscribeEvents: () => () => undefined }))
vi.mock('@/lib/api', async () => {
  const actual = await vi.importActual<typeof import('@/lib/api')>('@/lib/api')
  return {
    ...actual,
    artifactObjectUrl: vi.fn(() => Promise.resolve('blob:recording')),
    api: {
      ...actual.api,
      getMe: vi.fn(),
      listNotes: vi.fn(),
      getNote: vi.fn(),
      createNote: vi.fn(),
      updateNote: vi.fn(),
      deleteNote: vi.fn(),
      recordNote: vi.fn(),
      deleteNoteRecording: vi.fn(),
      summarizeNote: vi.fn(),
      chatAboutNote: vi.fn(),
      uploadArtifact: vi.fn(),
    },
  }
})

const now = new Date().toISOString()
const empty: Note = { id: 'n1', title: '', text: '', summary: '', key_points: [], action_items: [], status: '', created_at: now, updated_at: now }
const full: Note = {
  ...empty,
  title: 'Budget meeting',
  text: 'Ask Sam',
  summary: 'The budget was agreed.',
  key_points: ['Travel is cut'],
  action_items: [
    { text: 'Send the plan', done: false },
    { text: 'Book the room', done: true },
  ],
  transcript: [{ start: 65, text: 'So, the budget.' }],
  recording_id: 'rec1',
  seconds: 3725,
}

/** A browser that can record; stop hands over what it recorded. */
class FakeRecorder {
  static last: FakeRecorder
  static isTypeSupported = (type: string) => type.startsWith('audio/webm')
  state = 'inactive'
  mimeType = 'audio/webm'
  ondataavailable?: (event: { data: Blob }) => void
  onstop?: () => void
  constructor(
    public stream: MediaStream,
    public options: MediaRecorderOptions,
  ) {
    FakeRecorder.last = this
  }
  start() {
    this.state = 'recording'
  }
  pause() {
    this.state = 'paused'
  }
  resume() {
    this.state = 'recording'
  }
  stop() {
    this.state = 'inactive'
    this.ondataavailable?.({ data: new Blob(['sound']) })
    this.onstop?.()
  }
}

function Where() {
  const { pathname, search } = useLocation()
  return <output data-testid="where">{pathname + search}</output>
}

function open(path = '/notes') {
  render(
    <QueryClientProvider client={new QueryClient({ defaultOptions: { queries: { retry: false } } })}>
      <MemoryRouter initialEntries={[path]}>
        <Where />
        <Routes>
          <Route path="/notes" element={<NotesPage />} />
          <Route path="/notes/:id" element={<NotePage />} />
          <Route path="*" element={null} />
        </Routes>
      </MemoryRouter>
    </QueryClientProvider>,
  )
}

const stopTrack = vi.fn()
const getUserMedia = vi.fn()

beforeEach(() => {
  vi.clearAllMocks()
  vi.mocked(api.getMe).mockRejectedValue(new Error('none'))
  vi.mocked(api.listNotes).mockResolvedValue([full])
  vi.mocked(api.getNote).mockResolvedValue(empty)
  vi.mocked(api.createNote).mockResolvedValue(empty)
  vi.mocked(api.updateNote).mockResolvedValue(full)
  vi.mocked(api.deleteNote).mockResolvedValue(null)
  getUserMedia.mockResolvedValue({ getTracks: () => [{ stop: stopTrack }] })
  vi.stubGlobal('MediaRecorder', FakeRecorder)
  vi.stubGlobal('AudioContext', class {})
  Object.defineProperty(navigator, 'mediaDevices', { configurable: true, value: { getUserMedia } })
})

afterEach(() => {
  act(() => discardRecording())
  vi.unstubAllGlobals()
})

describe('NotesPage', () => {
  it('lists notes with their summary, and finds words in them', async () => {
    open()
    const row = await screen.findByRole('link', { name: /Budget meeting/ })
    expect(row).toHaveTextContent('The budget was agreed.')
    expect(row).toHaveTextContent('1:02:05')
    vi.mocked(api.listNotes).mockResolvedValue([])
    fireEvent.change(screen.getByRole('searchbox'), { target: { value: 'zebra' } })
    expect(await screen.findByText('No notes match.')).toBeInTheDocument()
    expect(api.listNotes).toHaveBeenLastCalledWith('zebra')
  })

  it('says what notes are for before there are any', async () => {
    vi.mocked(api.listNotes).mockResolvedValue([])
    open()
    expect(await screen.findByText('No notes yet')).toBeInTheDocument()
  })

  it('uploads a recording into a new note', async () => {
    vi.mocked(api.uploadArtifact).mockResolvedValue({ id: 'a1' } as never)
    vi.mocked(api.recordNote).mockResolvedValue({ ...empty, status: 'waiting' })
    open()
    fireEvent.change(await screen.findByLabelText('Upload a recording'), { target: { files: [new File(['x'], 'talk.mp3')] } })
    await waitFor(() => expect(screen.getByTestId('where')).toHaveTextContent('/notes/n1'))
    expect(api.recordNote).toHaveBeenCalledWith('n1', 'a1')
  })

  it('leaves no empty note when the uploaded file is refused', async () => {
    vi.mocked(api.uploadArtifact).mockResolvedValue({ id: 'a1' } as never)
    vi.mocked(api.recordNote).mockRejectedValue(new Error('That is not a recording'))
    vi.mocked(api.deleteNote).mockResolvedValue(null)
    open()
    fireEvent.change(await screen.findByLabelText('Upload a recording'), { target: { files: [new File(['x'], 'talk.mp3')] } })
    expect(await screen.findByRole('alert')).toHaveTextContent('That is not a recording')
    expect(api.deleteNote).toHaveBeenCalledWith('n1')
  })

  it('makes no note when the microphone is refused', async () => {
    getUserMedia.mockRejectedValue(new DOMException('no', 'NotAllowedError'))
    open()
    fireEvent.click(await screen.findByRole('button', { name: 'Record' }))
    expect(await screen.findByRole('alert')).toHaveTextContent("Toskar can't use the microphone")
    expect(api.createNote).not.toHaveBeenCalled()
  })

  it('hides recording from someone who may not use voice', async () => {
    vi.mocked(api.getMe).mockResolvedValue({ capabilities: { voice: false } } as never)
    open()
    await waitFor(() => expect(screen.queryByRole('button', { name: 'Record' })).toBeNull())
    expect(screen.getByRole('button', { name: 'Write a note' })).toBeInTheDocument()
  })
})

describe('recording a note', () => {
  it('records, pauses, and saves; a failed save keeps the recording to try again', async () => {
    open()
    fireEvent.click(await screen.findByRole('button', { name: 'Record' }))
    expect(await screen.findByRole('button', { name: 'Stop and summarize' })).toBeInTheDocument()
    expect(FakeRecorder.last.options.audioBitsPerSecond).toBe(32_000)
    fireEvent.click(screen.getByRole('button', { name: 'Pause' }))
    expect(FakeRecorder.last.state).toBe('paused')
    fireEvent.click(screen.getByRole('button', { name: 'Resume' }))
    expect(FakeRecorder.last.state).toBe('recording')

    vi.mocked(api.uploadArtifact).mockRejectedValueOnce(new Error('offline'))
    fireEvent.click(screen.getByRole('button', { name: 'Stop and summarize' }))
    expect(await screen.findByText(/The recording isn't saved yet/)).toBeInTheDocument()
    expect(stopTrack).toHaveBeenCalled()

    vi.mocked(api.uploadArtifact).mockResolvedValue({ id: 'a1' } as never)
    vi.mocked(api.recordNote).mockResolvedValue({ ...empty, status: 'waiting' })
    vi.mocked(api.getNote).mockResolvedValue({ ...empty, status: 'transcribing', progress: 0.4 })
    fireEvent.click(screen.getByRole('button', { name: 'Try again' }))
    expect(await screen.findByText(/Writing out what was said 40%/)).toBeInTheDocument()
    expect(api.recordNote).toHaveBeenCalledWith('n1', 'a1')
    expect(vi.mocked(api.uploadArtifact).mock.lastCall?.[0].filename).toBe('note.webm')
  })

  it('asks before it drops a recording, and saves nothing', async () => {
    open('/notes/n1')
    fireEvent.click(await screen.findByRole('button', { name: 'Record' }))
    fireEvent.click(await screen.findByRole('button', { name: 'Discard recording' }))
    fireEvent.click(within(screen.getByRole('dialog')).getByRole('button', { name: 'Discard recording' }))
    // The note was only this recording, so it goes too.
    await waitFor(() => expect(screen.getByTestId('where')).toHaveTextContent(/^\/notes$/))
    expect(api.deleteNote).toHaveBeenCalledWith('n1')
    expect(api.uploadArtifact).not.toHaveBeenCalled()
    expect(stopTrack).toHaveBeenCalled()
  })
})

describe('NotePage', () => {
  it('shows what the model made of it, and checks off what is to do', async () => {
    vi.mocked(api.getNote).mockResolvedValue(full)
    open('/notes/n1')
    expect(await screen.findByText('The budget was agreed.')).toBeInTheDocument()
    expect(screen.getByText('So, the budget.')).toBeInTheDocument()
    fireEvent.click(screen.getByRole('checkbox', { name: 'Send the plan' }))
    await waitFor(() =>
      expect(api.updateNote).toHaveBeenCalledWith('n1', {
        action_items: [
          { text: 'Send the plan', done: true },
          { text: 'Book the room', done: true },
        ],
      }),
    )
  })

  it('saves what was typed before it summarizes', async () => {
    const calls: string[] = []
    vi.mocked(api.updateNote).mockImplementation(async (_id, patch) => {
      calls.push(`save ${patch.text}`)
      return { ...empty, text: patch.text ?? '' }
    })
    vi.mocked(api.summarizeNote).mockImplementation(async () => {
      calls.push('summarize')
      return { ...empty, status: 'waiting' }
    })
    open('/notes/n1')
    fireEvent.change(await screen.findByLabelText('My notes'), { target: { value: 'Call Kim' } })
    fireEvent.click(screen.getByRole('button', { name: 'Summarize' }))
    await waitFor(() => expect(calls).toEqual(['save Call Kim', 'summarize']))
  })

  it('says who spoke, and saves a name when its field is left', async () => {
    const spoken = { ...full, transcript: [{ start: 0, text: 'Hello.', speaker: 1 }, { start: 4, text: 'Hi.', speaker: 2 }], speakers: ['', ''] }
    vi.mocked(api.getNote).mockResolvedValue(spoken)
    vi.mocked(api.updateNote).mockResolvedValue({ ...spoken, speakers: ['', 'Sam'], summary: 'Sam agreed.' })
    open('/notes/n1')
    expect(await screen.findByText('Speaker 2')).toBeInTheDocument()
    const field = screen.getByRole('textbox', { name: 'Speaker 2' })
    fireEvent.change(field, { target: { value: 'Sam ' } })
    expect(api.updateNote).not.toHaveBeenCalled()
    fireEvent.blur(field)
    expect(await screen.findByText('Sam agreed.')).toBeInTheDocument()
    expect(api.updateNote).toHaveBeenCalledWith('n1', { speakers: ['', 'Sam'] })
    expect(screen.getByText('Sam')).toBeInTheDocument()
  })

  it('opens a chat about the note', async () => {
    vi.mocked(api.getNote).mockResolvedValue(full)
    vi.mocked(api.chatAboutNote).mockResolvedValue({ id: 'c9' } as never)
    open('/notes/n1')
    fireEvent.click(await screen.findByRole('button', { name: 'Ask about this note' }))
    await waitFor(() => expect(screen.getByTestId('where')).toHaveTextContent('/chat?c=c9'))
  })

  it('says why a note was not finished, and tries again', async () => {
    vi.mocked(api.getNote).mockResolvedValue({ ...full, status: 'failed', error: { code: 'NOTE_SILENT', message: 'silent' } })
    vi.mocked(api.summarizeNote).mockResolvedValue({ ...full, status: 'waiting' })
    open('/notes/n1')
    expect(await screen.findByText(/No words were heard/)).toBeInTheDocument()
    fireEvent.click(screen.getByRole('button', { name: 'Try again' }))
    await waitFor(() => expect(api.summarizeNote).toHaveBeenCalledWith('n1'))
  })
})

it('writes a note as Markdown', () => {
  expect(noteMarkdown(full, (k) => k)).toBe(
    '# Budget meeting\n\nThe budget was agreed.\n\n## keyPoints\n\n- Travel is cut\n\n## actionItems\n\n- [ ] Send the plan\n- [x] Book the room\n\n## text\n\nAsk Sam\n\n## transcript\n\nSo, the budget.\n',
  )
  expect(noteMarkdown({ ...full, speakers: ['', 'Sam'], transcript: [{ start: 0, text: 'Hi.', speaker: 2 }] }, (k) => k)).toContain('Sam: Hi.')
})
