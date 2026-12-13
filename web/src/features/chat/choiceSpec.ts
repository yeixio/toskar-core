/**
 * Choices in an answer (#1587): when the assistant asks which of a few things
 * the person means, it lists them in a ```choices block, one per line. The
 * chat shows them as buttons that answer with that choice.
 */
const MAX_CHOICES = 6
const MAX_LENGTH = 120

/** parseChoices reads a choices block, or null when it isn't one. */
export function parseChoices(source: string): string[] | null {
  const seen = new Set<string>()
  const choices: string[] = []
  for (const raw of source.split('\n')) {
    const line = raw.replace(/^\s*(?:[-*+]|\d+[.)])\s+/, '').trim()
    if (!line || line.length > MAX_LENGTH || seen.has(line)) continue
    seen.add(line)
    choices.push(line)
  }
  if (choices.length < 2 || choices.length > MAX_CHOICES) return null
  return choices
}

/** speakChoices keeps a choices block's options, one per line, so they are read aloud. */
export function speakChoices(markdown: string): string {
  return markdown.replace(/```choices[^\n]*\n([\s\S]*?)```/g, (block, body: string) => parseChoices(body)?.join('\n') ?? block)
}
