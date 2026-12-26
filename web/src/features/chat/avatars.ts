import { MOUTHS, type MouthShape } from '@/lib/voice/mouth'

/**
 * The characters voice chat can show (#1369). They ship with the app as
 * small vector drawings, so there's nothing to download. Keep this list in
 * step with VoiceAvatars in internal/app/voice_avatar.go.
 */
export const AVATARS = ['ratatoskr', 'pebble', 'lumen'] as const
export type AvatarId = (typeof AVATARS)[number]

/** Their names are their own, the same in every language. */
export const AVATAR_NAMES: Record<AvatarId, string> = { ratatoskr: 'Ratatoskr', pebble: 'Pebble', lumen: 'Lumen' }

export function isAvatar(id: string | undefined | null): id is AvatarId {
  return AVATARS.includes(id as AvatarId)
}

/** The person's own picture (#1477), from GET /api/v1/me/avatar. */
export const OWN_AVATAR = 'own'
export type ShownAvatar = AvatarId | typeof OWN_AVATAR

/** A character voice chat shows: a built-in one, or the person's own. */
export function isShownAvatar(id: string | undefined | null): id is ShownAvatar {
  return id === OWN_AVATAR || isAvatar(id)
}

/**
 * Follows the answer's loudness as a mouth opening, 0 to 1: it opens
 * quickly and closes a little slower, so it reads as talking rather than
 * flicker, and stays shut through the quiet between words.
 */
export function mouthFollower(level: () => number): () => number {
  let open = 0
  return () => {
    const target = level()
    open += (target - open) * (target > open ? 0.6 : 0.3)
    return open < 0.06 ? 0 : Math.min(1, open)
  }
}

/** A mouth in one frame: how open and how wide it is, 0 to 1 and beyond for wide, and how much of its teeth show. */
export interface Mouth {
  open: number
  /** 1 is the mouth at rest; an "oo" is narrower, an "ee" wider. */
  width: number
  teeth: number
  /** The shape being made, or null when only the loudness is known. */
  shape: MouthShape | null
}

/** Where each shape takes a mouth (#1551). */
const SHAPES: Record<MouthShape, Omit<Mouth, 'shape'>> = {
  closed: { open: 0, width: 1, teeth: 0 },
  open: { open: 0.95, width: 1.15, teeth: 0 },
  wide: { open: 0.4, width: 1.55, teeth: 0 },
  round: { open: 0.65, width: 0.62, teeth: 0 },
  teeth: { open: 0.26, width: 1.35, teeth: 1 },
}

/**
 * Follows the shapes of the answer's sounds, moving from one to the next
 * rather than jumping, and opening less for a quiet voice. Without shapes
 * it follows the loudness, as mouthFollower does.
 */
export function mouthMover(level: () => number, shape: () => MouthShape | null): () => Mouth {
  const loud = mouthFollower(level)
  const now: Mouth = { open: 0, width: 1, teeth: 0, shape: null }
  return () => {
    const open = loud()
    const s = shape()
    if (!s) {
      now.open = open
      now.width = 1 + open / 3
      now.teeth = 0
    } else {
      const to = SHAPES[s]
      const volume = 0.6 + 0.4 * Math.min(1, open * 2)
      // Lips close for an m or a b quicker than they open.
      const speed = s === 'closed' ? 0.6 : 0.4
      now.open += (to.open * volume - now.open) * speed
      now.width += (to.width - now.width) * speed
      now.teeth += (to.teeth - now.teeth) * speed
      if (now.open < 0.03) now.open = 0
    }
    now.shape = s
    return { ...now }
  }
}

/** The parts of a picture that may draw its mouth, mouth-open among them. */
export const MOUTH_PARTS = MOUTHS.map((m) => `mouth-${m}`)

/**
 * Which part of a picture draws the mouth now: the one for its shape, or
 * the nearest it has, or null for the plain mouth part, opened as far as
 * the shape says.
 */
export function mouthPart(has: (id: string) => boolean, mouth: Pick<Mouth, 'open' | 'shape'>): string | null {
  const shape = mouth.shape ?? (mouth.open > 0.25 ? 'open' : 'closed')
  if (has(`mouth-${shape}`)) return `mouth-${shape}`
  return shape !== 'closed' && shape !== 'open' && mouth.open > 0.25 && has('mouth-open') ? 'mouth-open' : null
}

/**
 * Parts of an uploaded picture, cleaned by Toskar (#1477), made safe to put
 * in the page once more: anything that could run, or reach outside the
 * picture, is left out here too.
 */
export function ownAvatarNode(svgText: string): SVGSVGElement | null {
  const doc = new DOMParser().parseFromString(svgText, 'image/svg+xml')
  const root = doc.documentElement
  if (!root || root.nodeName.toLowerCase() !== 'svg' || doc.getElementsByTagName('parsererror').length) return null
  for (const el of Array.from(root.querySelectorAll('script, foreignObject, style, a, iframe'))) el.remove()
  for (const el of [root, ...Array.from(root.querySelectorAll('*'))]) {
    for (const at of Array.from(el.attributes)) {
      const v = at.value.trim().toLowerCase()
      if (at.name.toLowerCase().startsWith('on') || v.startsWith('javascript:')) el.removeAttribute(at.name)
      else if (at.name.endsWith('href') && !v.startsWith('#') && !v.startsWith('data:image/')) el.removeAttribute(at.name)
    }
  }
  root.removeAttribute('width')
  root.removeAttribute('height')
  root.setAttribute('width', '100%')
  root.setAttribute('height', '100%')
  root.setAttribute('aria-hidden', 'true')
  root.setAttribute('focusable', 'false')
  return document.importNode(root, true) as unknown as SVGSVGElement
}
