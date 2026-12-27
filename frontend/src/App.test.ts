import { mount } from '@vue/test-utils'
import { expect, test, vi } from 'vitest'
import App from './App.vue'

// nginx answers every path it does not know with index.html and code 200.
const webPage = async () => new Response('<!doctype html>')

async function openApp(respond: () => Promise<Response>) {
  const fetch = vi.fn((url: string) => (url === '/api/settings' ? respond() : webPage()))
  vi.stubGlobal('fetch', fetch)
  const app = mount(App)
  await vi.waitFor(() => expect(fetch.mock.settledResults[0]?.type).toBe('fulfilled'))
  return app
}

test('says that the mock LLM is running', async () => {
  const app = await openApp(async () => Response.json({ mock_llm: true }))
  await vi.waitFor(() => expect(app.get('[role="status"]').text()).toContain('Sahte LLM'))
})

test('shows no notice with the real LLM', async () => {
  const app = await openApp(async () => Response.json({ mock_llm: false }))
  await new Promise((resolve) => setTimeout(resolve, 20))
  expect(app.find('[role="status"]').exists()).toBe(false)
})

// A missing proxy rule in nginx must not look like a healthy API.
test.each([
  ['the API reports an error', async () => Response.json({ error: 'internal' }, { status: 500 })],
  ['a web page answers instead of the API', webPage],
])('says that the API is unreachable when %s', async (_, respond) => {
  const app = await openApp(respond)
  await vi.waitFor(() => expect(app.get('[role="status"]').text()).toBe('API’ye ulaşılamıyor.'))
})
