// Event streams for the tests. The tests that use them replace the timers.
import { flushPromises } from '@vue/test-utils'
import { vi } from 'vitest'

/** An event stream that the test feeds piece by piece. */
export function openStream() {
  let controller!: ReadableStreamDefaultController<Uint8Array>
  const body = new ReadableStream<Uint8Array>({ start: (c) => void (controller = c) })
  return {
    response: new Response(body, { headers: { 'Content-Type': 'text/event-stream' } }),
    async send(text: string) {
      // Single bytes: neither an event nor a letter may depend on arriving whole.
      for (const byte of new TextEncoder().encode(text)) controller.enqueue(Uint8Array.of(byte))
      await settle()
    },
    async close() {
      controller.close()
      await settle()
    },
  }
}

export const event = (name: string, data: unknown) =>
  `event: ${name}\ndata: ${JSON.stringify(data)}\n\n`

// Taken before the tests replace the timers. Reading a stream takes several turns
// of the real event loop.
const realSetTimeout = globalThis.setTimeout

export async function settle() {
  for (let i = 0; i < 5; i++) {
    await vi.advanceTimersByTimeAsync(0)
    await new Promise((resolve) => realSetTimeout(resolve, 0))
  }
  await flushPromises()
}
