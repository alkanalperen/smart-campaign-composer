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

export type CreateResult =
  | { kind: 'created'; campaign: Campaign }
  | { kind: 'unsupported'; requests: string[] }
  | { kind: 'failed'; reason: 'invalid_brief' | 'llm_failed' | 'unavailable' }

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
    if (body.error === 'invalid_brief' || body.error === 'llm_failed') {
      return { kind: 'failed', reason: body.error }
    }
  } catch {
    // The network failed, or something other than the API answered.
  }
  return { kind: 'failed', reason: 'unavailable' }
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
