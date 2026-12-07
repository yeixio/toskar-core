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
