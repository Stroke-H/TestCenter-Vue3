export type LogMessagePart =
  | { type: 'text'; text: string }
  | { type: 'object'; content: string; lines: number }

export function splitLogSearchMatches(text: string, keyword: string): { text: string; matched: boolean }[] {
  const query = keyword.trim()
  if (!query) return [{ text, matched: false }]
  const pattern = new RegExp(query.replace(/[.*+?^${}()|[\]\\]/g, '\\$&'), 'gi')
  const segments: { text: string; matched: boolean }[] = []
  let offset = 0
  for (const match of text.matchAll(pattern)) {
    const start = match.index
    if (start > offset) segments.push({ text: text.slice(offset, start), matched: false })
    segments.push({ text: match[0], matched: true })
    offset = start + match[0].length
  }
  if (offset < text.length) segments.push({ text: text.slice(offset), matched: false })
  return segments
}

// Scan balanced outer braces, ignoring braces inside quoted JSON values.
// Never hide a prefix, suffix, or an incomplete object received from the device.
export function splitLogMessage(text: string): LogMessagePart[] {
  const parts: LogMessagePart[] = []
  let plainStart = 0
  let objectStart = -1
  let depth = 0
  let quoted = false
  let escaped = false
  for (let index = 0; index < text.length; index++) {
    const char = text[index]
    if (objectStart < 0) {
      if (char === '{') { objectStart = index; depth = 1; quoted = false; escaped = false }
      continue
    }
    if (quoted) {
      if (escaped) escaped = false
      else if (char === '\\') escaped = true
      else if (char === '"') quoted = false
      continue
    }
    if (char === '"') { quoted = true; continue }
    if (char === '{') depth++
    else if (char === '}') depth--
    if (depth !== 0) continue

    if (objectStart > plainStart) parts.push({ type: 'text', text: text.slice(plainStart, objectStart) })
    const objectText = text.slice(objectStart, index + 1)
    let content = objectText.slice(1, -1)
    try {
      content = JSON.stringify(JSON.parse(objectText), null, 2).slice(1, -1)
    } catch { /* Balanced Swift/debug descriptions can still be folded verbatim. */ }
    parts.push({ type: 'object', content, lines: content.trim() ? content.trim().split('\n').length : 0 })
    plainStart = index + 1
    objectStart = -1
  }
  if (plainStart < text.length || !parts.length) parts.push({ type: 'text', text: text.slice(plainStart) })
  return parts
}
