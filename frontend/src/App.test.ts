import { mount } from '@vue/test-utils'
import { expect, test, vi } from 'vitest'
import App from './App.vue'

// nginx answers every path it does not know with index.html and code 200.
const webPage = async () => new Response('<!doctype html>')

async function expectStatus(respond: () => Promise<Response>, text: string) {
  vi.stubGlobal('fetch', (url: string) => (url === '/healthz' ? respond() : webPage()))
  const app = mount(App)
  await vi.waitFor(() => expect(app.get('[role="status"]').text()).toBe(text))
}

test('shows that the API is ready', async () => {
  await expectStatus(async () => Response.json({ status: 'ok' }), 'API hazır')
})

test('shows an error when the API reports a problem', async () => {
  await expectStatus(
    async () => Response.json({ status: 'unavailable' }, { status: 503 }),
    'API’ye ulaşılamıyor',
  )
})

test('shows an error when the network fails', async () => {
  await expectStatus(async () => {
    throw new TypeError('network error')
  }, 'API’ye ulaşılamıyor')
})

// A missing proxy rule in nginx must not look like a healthy API.
test('shows an error when a web page answers instead of the API', async () => {
  await expectStatus(webPage, 'API’ye ulaşılamıyor')
})
