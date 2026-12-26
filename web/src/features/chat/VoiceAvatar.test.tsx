import { render } from '@testing-library/react'
import { afterEach, describe, expect, it, vi } from 'vitest'
import type { MouthShape } from '@/lib/voice/mouth'
import { VoiceAvatar } from './VoiceAvatar'
import { AVATARS, isAvatar, mouthFollower, mouthMover, mouthPart, ownAvatarNode } from './avatars'

describe('VoiceAvatar (#1369)', () => {
  afterEach(() => vi.unstubAllGlobals())

  it('draws each character, hidden from assistive technology, in the mood of the conversation', () => {
    for (const id of AVATARS) {
      const { container, rerender, unmount } = render(<VoiceAvatar character={id} status="listening" />)
      const svg = container.querySelector(`svg[data-avatar="${id}"]`)
      expect(svg).toHaveAttribute('aria-hidden', 'true')
      expect(svg).toHaveAttribute('data-avatar-mood', 'idle')
      rerender(<VoiceAvatar character={id} status="thinking" />)
      expect(container.querySelector('svg')).toHaveAttribute('data-avatar-mood', 'thinking')
      rerender(<VoiceAvatar character={id} status="speaking" />)
      expect(container.querySelector('svg')).toHaveAttribute('data-avatar-mood', 'speaking')
      unmount()
    }
  })

  it('stays still with Reduce Motion', () => {
    vi.stubGlobal('matchMedia', (q: string) => ({ matches: q.includes('reduce'), addEventListener() {}, removeEventListener() {} }))
    const frame = vi.fn()
    vi.stubGlobal('requestAnimationFrame', frame)
    render(<VoiceAvatar character="pebble" status="speaking" level={() => 1} />)
    expect(frame).not.toHaveBeenCalled()
  })

  it('knows only the built-in characters', () => {
    expect(isAvatar('lumen')).toBe(true)
    expect(isAvatar('')).toBe(false)
    expect(isAvatar('someone-famous')).toBe(false)
  })
})

describe('mouthFollower', () => {
  it('opens with the voice, closes in the quiet between words', () => {
    let level = 0
    const mouth = mouthFollower(() => level)
    expect(mouth()).toBe(0)
    level = 0.8
    const opening = mouth()
    expect(opening).toBeGreaterThan(0.4)
    expect(mouth()).toBeGreaterThan(opening)
    level = 0
    for (let i = 0; i < 20; i++) mouth()
    expect(mouth()).toBe(0)
  })
})

describe('mouthMover (#1551)', () => {
  const settle = (shape: MouthShape | null, level = 0.6) => {
    const move = mouthMover(() => level, () => shape)
    for (let i = 0; i < 30; i++) move()
    return move()
  }

  it('makes a different mouth for each sound', () => {
    expect(settle('closed').open).toBe(0)
    expect(settle('open').open).toBeGreaterThan(settle('wide').open)
    expect(settle('wide').width).toBeGreaterThan(1.4)
    expect(settle('round').width).toBeLessThan(0.7)
    expect(settle('teeth').teeth).toBeGreaterThan(0.9)
    expect(settle('open', 0.1).open).toBeLessThan(settle('open').open)
  })

  it('follows the loudness when Core says no shapes', () => {
    expect(settle(null, 0.8)).toMatchObject({ shape: null, teeth: 0 })
    expect(settle(null, 0.8).open).toBeCloseTo(0.8, 1)
    expect(settle(null, 0).open).toBe(0)
  })

  it('picks the part of a picture that draws the mouth', () => {
    const has = (...ids: string[]) => (id: string) => ids.includes(id)
    expect(mouthPart(has('mouth-open', 'mouth-round'), { open: 0.6, shape: 'round' })).toBe('mouth-round')
    expect(mouthPart(has('mouth-open'), { open: 0.6, shape: 'round' })).toBe('mouth-open')
    expect(mouthPart(has('mouth-open'), { open: 0, shape: 'closed' })).toBeNull()
    expect(mouthPart(has('mouth-open'), { open: 0.5, shape: null })).toBe('mouth-open')
    expect(mouthPart(has(), { open: 1, shape: 'open' })).toBeNull()
  })
})

describe('ownAvatarNode', () => {
  it('keeps the named parts and leaves out what could run or reach outside', () => {
    const svg = ownAvatarNode(
      '<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 10 10" onload="x()"><script>x()</script><g id="body"><ellipse id="mouth" onclick="x()"/><image href="https://example.com/a.png"/></g></svg>',
    )
    expect(svg).not.toBeNull()
    const html = svg!.outerHTML
    expect(html).toContain('id="body"')
    expect(html).toContain('id="mouth"')
    for (const bad of ['script', 'onload', 'onclick', 'https://']) expect(html).not.toContain(bad)
  })

  it('refuses what isn’t SVG', async () => {
    expect(ownAvatarNode('<html><body></body></html>')).toBeNull()
  })
})
