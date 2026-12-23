import { describe, expect, it, vi } from 'vitest'
import { inputQueue, keyInput, pagePoint } from './browserInput'

const press = (key: string, more: object = {}) => ({
  key, code: '', keyCode: key.length === 1 ? key.toUpperCase().charCodeAt(0) : 0, altKey: false, ctrlKey: false, metaKey: false, shiftKey: false, ...more,
})

describe('browser input (#1370)', () => {
  it('finds the spot on the page, and stays on it', () => {
    const picture = { left: 10, top: 20, width: 640, height: 450 }
    expect(pagePoint({ clientX: 330, clientY: 245 }, picture, { width: 1280, height: 900 })).toEqual({ x: 640, y: 450 })
    expect(pagePoint({ clientX: 0, clientY: 9999 }, picture, { width: 1280, height: 900 })).toEqual({ x: 0, y: 900 })
  })

  it('types letters and Enter, and only presses other keys', () => {
    expect(keyInput('keydown', press('a'))).toMatchObject({ type: 'keydown', key: 'a', text: 'a' })
    expect(keyInput('keyup', press('a'))?.text).toBeUndefined()
    expect(keyInput('keydown', press('Enter'))?.text).toBe('\r')
    expect(keyInput('keydown', press('Tab'))).toMatchObject({ key: 'Tab', modifiers: 0 })
    expect(keyInput('keydown', press('Tab'))?.text).toBeUndefined()
    // A key typed with AltGr isn't a shortcut.
    expect(keyInput('keydown', press('@', { ctrlKey: true, altKey: true, altGraph: true }))).toMatchObject({ text: '@', modifiers: 0 })
  })

  it("leaves pasting, the browser's own shortcuts, and unnamed keys alone", () => {
    expect(keyInput('keydown', press('v', { ctrlKey: true }))).toBeNull()
    expect(keyInput('keydown', press('t', { metaKey: true }))).toBeNull()
    expect(keyInput('keydown', press('F5'))).toBeNull()
    expect(keyInput('keydown', press('Unidentified'))).toBeNull()
    expect(keyInput('keydown', press('a', { metaKey: true }))).toMatchObject({ key: 'a', modifiers: 4 })
  })

  it('sends in order, one request at a time, and keeps the last of several moves', async () => {
    const sent: unknown[][] = []
    let release = () => {}
    const send = vi.fn((events: unknown[]) => {
      sent.push(events)
      return new Promise<void>((done) => { release = done })
    })
    const queue = inputQueue(send, vi.fn())
    queue({ type: 'down', x: 1, y: 1 })
    queue({ type: 'move', x: 2, y: 2 })
    queue({ type: 'move', x: 3, y: 3 })
    queue({ type: 'wheel', dx: 0, dy: 10 })
    queue({ type: 'wheel', dx: 0, dy: 15 })
    queue({ type: 'up', x: 3, y: 3 })
    expect(send).toHaveBeenCalledTimes(1)
    release()
    await vi.waitFor(() => expect(send).toHaveBeenCalledTimes(2))
    expect(sent[1]).toEqual([{ type: 'move', x: 3, y: 3 }, { type: 'wheel', dx: 0, dy: 25 }, { type: 'up', x: 3, y: 3 }])
  })
})
