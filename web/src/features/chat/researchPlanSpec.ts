/**
 * A research plan in an answer (#1583): research effort with "Show the plan
 * first" answers with the questions it means to look into in a
 * ```research-plan block, one per line, to edit before the research starts.
 */
export const MAX_PLAN_QUESTIONS = 8
export const MAX_PLAN_QUESTION = 300

/** parseResearchPlan reads a research-plan block, or null when it isn't one. */
export function parseResearchPlan(source: string): string[] | null {
  const questions: string[] = []
  for (const raw of source.split('\n')) {
    const line = raw.replace(/^\s*(?:[-*+]|\d+[.)])\s+/, '').trim()
    if (line) questions.push(line.slice(0, MAX_PLAN_QUESTION))
  }
  if (questions.length === 0) return null
  return questions.slice(0, MAX_PLAN_QUESTIONS)
}
