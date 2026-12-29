// The HTTP API of the backend.

export type Channel = 'sms' | 'email'

export type Condition =
  | { field: 'city'; operator: 'in' | 'not_in'; value: string[] }
  | { field: 'cart_add' | 'purchase'; operator: 'in_last_days' | 'not_in_last_days'; value: number }

export interface Rule {
  all_users: boolean
  conditions: Condition[]
}

export interface Campaign {
  id: string
  rule: Rule
  channels: Channel[]
  counts: Record<Channel, number>
}

/** The LLM gave an unusable answer, or none at all. */
export type LLMFailure = 'llm_failed' | 'llm_unavailable'

export type CreateResult =
  | { kind: 'created'; campaign: Campaign }
  | { kind: 'unsupported'; requests: string[] }
  | { kind: 'failed'; reason: 'invalid_brief' | LLMFailure | 'unavailable' }

/** Resolves with a result for every outcome, so callers need no try/catch. */
export async function createCampaign(brief: string): Promise<CreateResult> {
  try {
    const response = await fetch('/api/campaigns', {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ brief }),
    })
    const body = await response.json()
    if (response.status === 201) return { kind: 'created', campaign: body }
    if (body.error === 'unsupported') return { kind: 'unsupported', requests: body.unsupported }
    if (body.error === 'invalid_brief' || isLLMFailure(body.error)) {
      return { kind: 'failed', reason: body.error }
    }
  } catch {
    // The network failed, or something other than the API answered.
  }
  return { kind: 'failed', reason: 'unavailable' }
}

/** A campaign as it was left, for example before the page was reloaded. */
export interface SavedCampaign extends Campaign {
  brief: string
  approved: boolean
  /** Null until the texts are written. */
  review: Review | null
}

export type LoadResult =
  | { kind: 'loaded'; saved: SavedCampaign }
  | { kind: 'not_found' }
  | { kind: 'unavailable' }

export async function loadCampaign(id: string): Promise<LoadResult> {
  try {
    const response = await fetch(`/api/campaigns/${encodeURIComponent(id)}`)
    const body = await response.json()
    if (response.ok) return { kind: 'loaded', saved: body }
    if (body.error === 'not_found') return { kind: 'not_found' }
  } catch {
    // The network failed, or something other than the API answered.
  }
  return { kind: 'unavailable' }
}

/** Reports whether the mock LLM is in use, or null if the API does not answer. */
export async function usesMockLLM(): Promise<boolean | null> {
  try {
    const response = await fetch('/api/settings')
    const body = await response.json()
    return response.ok ? body.mock_llm : null
  } catch {
    return null
  }
}

export interface Content {
  sms: string
  email_subject: string
  email_body: string
}

export interface Problem {
  field: keyof Content
  code: 'empty' | 'too_long' | 'unknown_variable'
}

/** The saved texts, checked by the backend. */
export interface Review {
  content: Content
  problems: Problem[]
  /** Characters in each text once the longest first name is filled in. */
  lengths: Record<keyof Content, number>
  previews: { named: Content; unnamed: Content }
}

export type WriteResult =
  | { kind: 'done'; review: Review }
  | { kind: 'failed'; reason: LLMFailure | 'already_approved' | 'unavailable' }

/** Lets the LLM write the texts. show gets everything written so far. */
export async function writeContent(
  campaignId: string,
  show: (soFar: Content) => void,
  signal: AbortSignal,
): Promise<WriteResult> {
  try {
    const response = await fetch(`/api/campaigns/${campaignId}/content`, { method: 'POST', signal })
    if (!isEventStream(response)) {
      const body = await response.json()
      return { kind: 'failed', reason: writeFailure(body.error) }
    }
    for await (const { event, data } of readEvents(response)) {
      if (event === 'text') show(data as Content)
      if (event === 'done') return { kind: 'done', review: data as Review }
      if (event === 'error') {
        const { error } = data as { error: string }
        return { kind: 'failed', reason: writeFailure(error) }
      }
    }
  } catch {
    // The network failed, or something other than the API answered.
  }
  // Also reached when the stream breaks off without a last event.
  return { kind: 'failed', reason: 'unavailable' }
}

function writeFailure(error: string) {
  return error === 'already_approved' || isLLMFailure(error) ? error : 'unavailable'
}

function isLLMFailure(error: string): error is LLMFailure {
  return error === 'llm_failed' || error === 'llm_unavailable'
}

export type SaveResult =
  | { kind: 'saved'; review: Review }
  | { kind: 'failed'; reason: 'already_approved' | 'unavailable' }

/** Saves the marketer's version. */
export async function saveContent(campaignId: string, content: Content): Promise<SaveResult> {
  try {
    const response = await fetch(`/api/campaigns/${campaignId}/content`, {
      method: 'PUT',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify(content),
    })
    const body = await response.json()
    if (response.ok) return { kind: 'saved', review: body }
    if (body.error === 'already_approved') return { kind: 'failed', reason: 'already_approved' }
  } catch {
    // The network failed, or something other than the API answered.
  }
  return { kind: 'failed', reason: 'unavailable' }
}

export type ApprovalResult =
  | { kind: 'approved' }
  | { kind: 'audience_changed'; counts: Record<Channel, number> }
  | { kind: 'already_approved' }
  /** Nothing was approved. */
  | { kind: 'refused' }
  /** The answer was lost. The campaign may be approved or not. */
  | { kind: 'unknown' }

/**
 * Approves exactly the numbers and texts that the marketer saw. Repeating the
 * call after a lost answer is safe.
 */
export async function approveCampaign(
  campaignId: string,
  counts: Record<Channel, number>,
  content: Content,
): Promise<ApprovalResult> {
  try {
    const response = await fetch(`/api/campaigns/${campaignId}/approval`, {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ counts, content }),
    })
    if (response.status === 204) return { kind: 'approved' }
    const body = await response.json()
    if (body.error === 'audience_changed') return { kind: 'audience_changed', counts: body.counts }
    if (body.error === 'already_approved') return { kind: 'already_approved' }
    if (response.status >= 400 && response.status < 500) return { kind: 'refused' }
  } catch {
    // The network failed, or something other than the API answered.
  }
  return { kind: 'unknown' }
}

/** What became of a message. "unknown" may have been delivered or not. */
export type Status = 'pending' | 'sent' | 'skipped' | 'unknown' | 'failed'

/** The number of messages on one channel by their status. */
export type ChannelProgress = { channel: Channel } & Record<Status, number>

const reconnectDelay = 2000

/**
 * Yields how far the sending of an approved campaign is, until no message is
 * waiting. Yields null when the connection is lost, and then connects again.
 */
export async function* watchProgress(
  campaignId: string,
  signal: AbortSignal,
): AsyncGenerator<ChannelProgress[] | null> {
  while (!signal.aborted) {
    try {
      const response = await fetch(`/api/campaigns/${campaignId}/progress`, { signal })
      if (isEventStream(response)) {
        for await (const { data } of readEvents(response)) {
          const progress = data as ChannelProgress[]
          yield progress
          if (progress.every(({ pending }) => pending === 0)) return
        }
      }
    } catch {
      // The network failed, or the caller gave up.
    }
    if (signal.aborted) return
    yield null
    await new Promise((resolve) => setTimeout(resolve, reconnectDelay))
  }
}

function isEventStream(response: Response): boolean {
  return response.headers.get('Content-Type')?.startsWith('text/event-stream') ?? false
}

// The browser's EventSource can only send GET requests and gives up for good when
// a proxy answers with an error, so the events are read by hand. Our API sends
// exactly one "event" and one "data" line per event.
async function* readEvents(response: Response) {
  if (!response.body) return
  const reader = response.body.pipeThrough(new TextDecoderStream()).getReader()
  let unread = ''
  try {
    while (true) {
      const { done, value } = await reader.read()
      if (done) return
      unread += value
      const events = unread.split('\n\n')
      unread = events.pop() ?? ''
      for (const text of events) {
        const [event = '', data = ''] = text.split('\n')
        yield {
          event: event.replace('event: ', ''),
          data: JSON.parse(data.replace('data: ', '')) as unknown,
        }
      }
    }
  } finally {
    await reader.cancel()
  }
}
