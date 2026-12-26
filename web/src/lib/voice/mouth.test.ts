import { describe, expect, it } from 'vitest'
import { MouthTrack, mouthCues } from './mouth'

describe('mouthCues (#1551)', () => {
  it('reads the shapes Core sends and leaves out what it does not know', () => {
    expect(mouthCues([{ at_ms: 0, shape: 'closed' }, { at_ms: 40, shape: 'whistle' }, { shape: 'open' }, { at_ms: 60, shape: 'round' }])).toEqual([
      { atMs: 0, shape: 'closed' },
      { atMs: 60, shape: 'round' },
    ])
    expect(mouthCues(undefined)).toEqual([])
  })
})

describe('MouthTrack', () => {
  it('says the shape of what is playing, across pieces', () => {
    const track = new MouthTrack()
    track.add(1, 0.1, [{ atMs: 0, shape: 'closed' }, { atMs: 50, shape: 'open' }])
    track.add(1.1, 0.1, [{ atMs: 0, shape: 'open' }, { atMs: 60, shape: 'round' }])
    expect(track.at(0.9)).toBeNull()
    expect(track.at(1.02)).toBe('closed')
    expect(track.at(1.08)).toBe('open')
    expect(track.at(1.12)).toBe('open')
    expect(track.at(1.17)).toBe('round')
    expect(track.at(1.3)).toBeNull()
  })

  it('forgets an answer that was talked over', () => {
    const track = new MouthTrack()
    track.add(1, 0.1, [{ atMs: 0, shape: 'open' }])
    track.clear()
    expect(track.at(1.05)).toBeNull()
  })
})
