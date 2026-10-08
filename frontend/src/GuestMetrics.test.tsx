import { afterEach, beforeEach, expect, it, vi } from 'vitest'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { createMemoryHistory, RouterProvider } from '@tanstack/react-router'
import { act, cleanup, fireEvent, render, screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { createAppRouter } from './routeTree'
import { rememberGuestSession } from './guestSession'
import type { SessionMetrics } from './api'

const firstID = '11111111-1111-1111-1111-111111111111'
const secondID = '22222222-2222-2222-2222-222222222222'
const metricPath = (id: string) => `/api/sessions/${id}/metrics`
const populated: SessionMetrics = {
  totalCreditsSpent: 2_500, averageDrinkMakeSeconds: 125.4,
  richestParticipant: { displayName: 'Alex', balance: 1_250 },
  poorestParticipant: { displayName: 'Blair', balance: -4 },
  topChallengeCompleter: { displayName: 'Casey', count: 3 },
  drinksMade: 8,
  earliestParticipant: { displayName: 'Drew', joinedAt: '2026-09-25T12:00:00Z' },
  latestParticipant: { displayName: 'Em', joinedAt: '2026-09-25T14:00:00Z' },
  biggestDrinker: { displayName: 'Frank', drinkCount: 4 },
  mostComplicatedOrder: { participantDisplayName: 'Gale', score: 7, summary: '2 × Latte with oat milk' },
}
const empty: SessionMetrics = {
  totalCreditsSpent: 0, averageDrinkMakeSeconds: null,
  richestParticipant: null, poorestParticipant: null, topChallengeCompleter: null, drinksMade: 0,
  earliestParticipant: null, latestParticipant: null, biggestDrinker: null, mostComplicatedOrder: null,
}
type Reply = { status?: number; body: unknown }
let paths: string[]
let reply: (path: string) => Reply | Promise<Reply>

function page(path = '/app/metrics') {
  const queryClient = new QueryClient({ defaultOptions: { queries: { retry: false } } })
  const router = createAppRouter(createMemoryHistory({ initialEntries: [path] }))
  render(<QueryClientProvider client={queryClient}><RouterProvider router={router} /></QueryClientProvider>)
  return { router }
}

beforeEach(() => {
  window.localStorage.clear()
  paths = []
  reply = (path) => ({ body: path.endsWith('/me') ? { session: { id: firstID, name: 'First Cafe', state: 'OPEN' } } : populated })
  vi.stubGlobal('fetch', vi.fn(async (path: string, init?: RequestInit) => {
    paths.push(path)
    expect(init?.credentials).toBe('include')
    const result = await reply(path)
    return new Response(JSON.stringify(result.body), { status: result.status ?? 200, headers: { 'Content-Type': 'application/json' } })
  }))
})

afterEach(() => { cleanup(); vi.useRealTimers(); vi.unstubAllGlobals(); vi.restoreAllMocks() })

it.each([
  { seconds: 0, display: '0s' },
  { seconds: 59.5, display: '1m 0s' },
  { seconds: 3600, display: '60m 0s' },
])('shows a timed average of $seconds seconds and a single spent credit', async ({ seconds, display }) => {
  rememberGuestSession({ sessionID: firstID, publicSlug: 'first-cafe' })
  reply = () => ({ body: { ...empty, totalCreditsSpent: 1, averageDrinkMakeSeconds: seconds } })
  page()
  const spent = await screen.findByRole('article', { name: 'Total credits spent' })
  expect(within(spent).getByRole('group', { name: '1 credit' })).toBeInTheDocument()
  expect(within(screen.getByRole('article', { name: 'Average drink-making time' })).getByRole('group', { name: display })).toBeInTheDocument()
  expect(screen.queryByText(/The cafe is just getting started/)).not.toBeInTheDocument()
})

it('shows all ten participant metrics through the dashboard navigation', async () => {
  const user = userEvent.setup()
  rememberGuestSession({ sessionID: firstID, publicSlug: 'first-cafe' })
  reply = (path) => path === metricPath(firstID) ? { body: populated }
    : path.endsWith('/orders/mine?active=true') ? { body: [] }
      : { body: { session: { id: firstID, name: 'First Cafe', state: 'OPEN' }, participant: { id: 'p1', displayName: 'Alex' }, balance: 10, activeOrderCount: 0 } }
  page('/app/dashboard')
  await user.click(within(await screen.findByRole('navigation', { name: 'Guest navigation' })).getByRole('link', { name: 'Metrics' }))
  expect(await screen.findByRole('heading', { name: 'Live metrics' })).toBeInTheDocument()
  expect(paths).toContain(metricPath(firstID))
  expect(screen.getByRole('navigation', { name: 'Guest navigation' })).toBeInTheDocument()
  const card = (title: string) => screen.getByRole('heading', { name: title }).closest('article')!
  expect(within(card('Richest participant')).getByText('Alex')).toBeInTheDocument()
  expect(within(card('Richest participant')).getByRole('group', { name: '1,250 credits' })).toBeInTheDocument()
  expect(within(card('Poorest participant')).getByText('Blair')).toBeInTheDocument()
  expect(within(card('Top challenge completer')).getByRole('group', { name: '3 challenges completed' })).toBeInTheDocument()
  expect(within(card('Drinks made')).getByText('8')).toBeInTheDocument()
  expect(within(card('Total credits spent')).getByRole('group', { name: '2,500 credits' })).toBeInTheDocument()
  expect(within(card('Average drink-making time')).getByRole('group', { name: '2m 5s' })).toBeInTheDocument()
  expect(within(card('Earliest participant')).getByText(/Joined .*2026/)).toBeInTheDocument()
  expect(within(card('Latest participant')).getByText(/Joined .*2026/)).toBeInTheDocument()
  expect(within(card('Biggest drinker')).getByRole('group', { name: '4 drinks' })).toBeInTheDocument()
  expect(within(card('Most complicated order')).getByText('2 × Latte with oat milk')).toBeInTheDocument()
  expect(within(card('Most complicated order')).getByRole('group', { name: '7 complexity score' })).toBeInTheDocument()
})

it('shows useful copy for a new session and asks for an invitation if no session is saved', async () => {
  page()
  expect(await screen.findByRole('heading', { name: 'Open your invitation link' })).toBeInTheDocument()
  expect(paths).toHaveLength(0)
  cleanup()
  rememberGuestSession({ sessionID: firstID, publicSlug: 'first-cafe' })
  reply = () => ({ body: empty })
  page()
  expect(await screen.findByText(/The cafe is just getting started/)).toBeInTheDocument()
  expect(screen.getAllByText('No one yet')).toHaveLength(7)
  expect(screen.getByText('No drinks made yet.')).toBeInTheDocument()
  expect(screen.getByText('No credits spent yet.')).toBeInTheDocument()
  expect(screen.getByText('No timed drinks made yet.')).toBeInTheDocument()
  expect(screen.getByText('No orders placed yet.')).toBeInTheDocument()
})

it('polls while visible, pauses while hidden, refreshes on return, and stops after leaving', async () => {
  rememberGuestSession({ sessionID: firstID, publicSlug: 'first-cafe' })
  const visibility = vi.spyOn(document, 'visibilityState', 'get').mockReturnValue('visible')
  vi.useFakeTimers({ toFake: ['setInterval', 'clearInterval'] })
  let drinksMade = 0
  reply = () => ({ body: { ...populated, drinksMade, totalCreditsSpent: drinksMade, averageDrinkMakeSeconds: drinksMade === 0 ? null : drinksMade * 60 } })
  const { router } = page()
  expect(await screen.findByRole('heading', { name: 'Live metrics' })).toBeInTheDocument()
  drinksMade = 1
  await act(async () => { await vi.advanceTimersByTimeAsync(5000) })
  await waitFor(() => expect(within(screen.getByRole('heading', { name: 'Drinks made' }).closest('article')!).getByText('1')).toBeInTheDocument())
  expect(within(screen.getByRole('heading', { name: 'Total credits spent' }).closest('article')!).getByRole('group', { name: '1 credit' })).toBeInTheDocument()
  expect(within(screen.getByRole('heading', { name: 'Average drink-making time' }).closest('article')!).getByRole('group', { name: '1m 0s' })).toBeInTheDocument()
  const reads = paths.length
  visibility.mockReturnValue('hidden')
  fireEvent(document, new Event('visibilitychange'))
  drinksMade = 2
  await act(async () => { await vi.advanceTimersByTimeAsync(10000) })
  expect(paths).toHaveLength(reads)
  visibility.mockReturnValue('visible')
  fireEvent(document, new Event('visibilitychange'))
  await waitFor(() => expect(within(screen.getByRole('heading', { name: 'Drinks made' }).closest('article')!).getByText('2')).toBeInTheDocument())
  await act(async () => { await router.navigate({ to: '/' }) })
  const afterLeaving = paths.length
  await act(async () => { await vi.advanceTimersByTimeAsync(10000) })
  expect(paths).toHaveLength(afterLeaving)
})

it('keeps the last values after refresh failure and recovers on retry', async () => {
  const user = userEvent.setup()
  rememberGuestSession({ sessionID: firstID, publicSlug: 'first-cafe' })
  let fail = false
  reply = () => fail ? { status: 503, body: { error: { message: 'Metrics unavailable' } } } : { body: populated }
  page()
  expect(await screen.findByRole('group', { name: '1,250 credits' })).toBeInTheDocument()
  fail = true
  fireEvent(document, new Event('visibilitychange'))
  expect(await screen.findByRole('alert')).toHaveTextContent('Metrics unavailable')
  expect(screen.getByRole('group', { name: '1,250 credits' })).toBeInTheDocument()
  fail = false
  await user.click(screen.getByRole('button', { name: 'Try again' }))
  await waitFor(() => expect(screen.queryByRole('alert')).not.toBeInTheDocument())
})

it('offers retry after an initial error and returns expired guests to the join page', async () => {
  const user = userEvent.setup()
  rememberGuestSession({ sessionID: firstID, publicSlug: 'first-cafe' })
  let fail = true
  reply = (path) => path === metricPath(firstID) && fail ? { status: 503, body: { error: { message: 'Metrics unavailable' } } } : { body: populated }
  page()
  expect(await screen.findByRole('heading', { name: 'We couldn’t load the metrics' })).toBeInTheDocument()
  fail = false
  await user.click(screen.getByRole('button', { name: 'Try again' }))
  expect(await screen.findByRole('heading', { name: 'Live metrics' })).toBeInTheDocument()
  cleanup()
  reply = (path) => path.startsWith('/api/public/')
    ? { body: { id: firstID, publicSlug: 'first-cafe', name: 'First Cafe', description: '', state: 'OPEN' } }
    : { status: 401, body: { error: { message: 'Invalid participant token' } } }
  const { router } = page()
  expect(await screen.findByRole('button', { name: 'Join this cafe' })).toBeInTheDocument()
  expect(router.state.location.pathname).toBe('/s/first-cafe')
})

it('replaces old session metrics as soon as a different cafe is saved', async () => {
  rememberGuestSession({ sessionID: firstID, publicSlug: 'first-cafe' })
  let release!: (result: Reply) => void
  reply = (path) => path === metricPath(firstID) ? { body: populated }
    : new Promise<Reply>((resolve) => { release = resolve })
  page()
  expect(await screen.findByRole('group', { name: '1,250 credits' })).toBeInTheDocument()
  act(() => rememberGuestSession({ sessionID: secondID, publicSlug: 'second-cafe' }))
  await waitFor(() => expect(paths).toContain(metricPath(secondID)))
  expect(screen.queryByText('Alex')).not.toBeInTheDocument()
  expect(screen.queryByRole('group', { name: '1,250 credits' })).not.toBeInTheDocument()
  await act(async () => { release({ body: { ...empty, richestParticipant: { displayName: 'Morgan', balance: 10 } } }) })
  expect(await screen.findByText('Morgan')).toBeInTheDocument()
})
