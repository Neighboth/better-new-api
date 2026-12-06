/** Accept legacy comma/newline settings as well as current JSON arrays. */
export function parseSettingList(raw?: string): string[] {
  const value = raw?.trim() ?? ''
  if (!value) return []
  if (value.startsWith('[')) {
    try {
      const parsed: unknown = JSON.parse(value)
      return Array.isArray(parsed)
        ? parsed
            .map(String)
            .map((item) => item.trim())
            .filter(Boolean)
        : []
    } catch {
      return []
    }
  }
  return value
    .split(/[,\n]/)
    .map((item) => item.trim())
    .filter(Boolean)
}
