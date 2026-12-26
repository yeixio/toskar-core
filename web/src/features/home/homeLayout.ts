/** Home's modules (see HomePage). */
export type HomeModuleId = 'ask' | 'continue' | 'automations' | 'model' | 'knowledge' | 'privacy'

/**
 * The modules to show, in order, and the hidden ones, from what the person
 * may see and what this device remembers. A module the device hasn't
 * placed, such as one added in a later version or after a change of role,
 * goes after the placed ones; one it may no longer see is left out.
 */
export function arrangeModules(
  allowed: HomeModuleId[],
  order: string[],
  hidden: string[],
): { shown: HomeModuleId[]; hiddenIds: HomeModuleId[] } {
  const hiddenIds = allowed.filter((id) => hidden.includes(id))
  const visible = allowed.filter((id) => !hidden.includes(id))
  const placed = order.filter((id): id is HomeModuleId => visible.includes(id as HomeModuleId))
  const shown = [...new Set([...placed, ...visible])]
  return { shown, hiddenIds }
}

/** The list with one module moved a step toward the start (-1) or the end (1). */
export function moveModule(shown: HomeModuleId[], id: HomeModuleId, step: -1 | 1): HomeModuleId[] {
  const from = shown.indexOf(id)
  const to = from + step
  if (from < 0 || to < 0 || to >= shown.length) return shown
  const next = [...shown]
  next[from] = shown[to]
  next[to] = id
  return next
}
