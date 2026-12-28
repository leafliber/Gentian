import type { HistoryItem } from './manage'

export function retainedEvents(trace: NonNullable<HistoryItem['trace']>) {
  const results = trace.results ?? []
  if (Array.isArray(trace.retained)) {
    const ids = new Set(trace.retained)
    return results.filter((event) => ids.has(event.id))
  }

  // Older snapshots have no retained IDs. Only infer reuse when every
  // request explicitly returned an empty array and no cached page ran.
  if (
    trace.cachedPages?.length ||
    !trace.reads?.length ||
    !trace.reads.every((read) => read.candidates?.length === 0)
  )
    return []
  return results.filter(
    (event) =>
      event.method === 'ai' &&
      !event.cancelled &&
      !trace.changes?.some((change) => change.event === event.id),
  )
}
