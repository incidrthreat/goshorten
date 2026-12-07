// safeHref returns a link target that can only point at an http(s) URL.
// Stored long URLs are validated server-side, but rows created before that
// check existed could hold javascript:/data: targets, so links rendered from
// them are neutralised here too.
export function safeHref(raw: string | undefined | null): string {
  if (!raw) return '#'
  const value = raw.trim()
  if (/^https?:\/\//i.test(value)) return value
  // No scheme at all (e.g. "example.com/path"): treat as https.
  if (!/^[a-z][a-z0-9+.-]*:/i.test(value)) return `https://${value}`
  return '#'
}
