/**
 * The mouth of a voice avatar, shaped by the sounds of the answer (#1551).
 * Core says which shapes the mouth takes through each piece of the audio;
 * a Core that doesn't leaves the mouth to follow how loud the answer is.
 */
export const MOUTHS = ['closed', 'open', 'wide', 'round', 'teeth'] as const
export type MouthShape = (typeof MOUTHS)[number]

/** A shape, and how far into its piece of audio it starts. */
export interface MouthCue {
  atMs: number
  shape: MouthShape
}

/** The shapes in a response.audio.delta's mouth, or none. */
export function mouthCues(raw: unknown): MouthCue[] {
  if (!Array.isArray(raw)) return []
  const out: MouthCue[] = []
  for (const c of raw as { at_ms?: unknown; shape?: unknown }[]) {
    if (typeof c?.at_ms === 'number' && MOUTHS.includes(c.shape as MouthShape)) out.push({ atMs: c.at_ms, shape: c.shape as MouthShape })
  }
  return out
}

/** The mouth over time: pieces are added as they're queued to play, and at says the shape at a moment. Times are in seconds. */
export class MouthTrack {
  private cues: { at: number; shape: MouthShape }[] = []
  private until = 0

  /** A piece of audio that starts playing at start and lasts seconds. */
  add(start: number, seconds: number, cues: MouthCue[]) {
    for (const c of cues) this.cues.push({ at: start + c.atMs / 1000, shape: c.shape })
    this.until = start + seconds
  }

  clear() {
    this.cues = []
    this.until = 0
  }

  /** The shape at now, or null when nothing says. */
  at(now: number): MouthShape | null {
    while (this.cues.length > 1 && this.cues[1].at <= now) this.cues.shift()
    const c = this.cues[0]
    return c && c.at <= now && now < this.until ? c.shape : null
  }
}
