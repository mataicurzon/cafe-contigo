import { afterEach, beforeEach, expect, it, vi } from 'vitest'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { createMemoryHistory, RouterProvider } from '@tanstack/react-router'
import { act, cleanup, fireEvent, render, screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { createAppRouter } from './routeTree'
import type { Session, SessionMetrics } from './api'

const firstID = '11111111-1111-1111-1111-111111111111'
const secondID = '22222222-2222-2222-2222-222222222222'
const sessionPath = (id: string) => `/api/admin/sessions/${id}`
const metricsPath = (id: string) => `${sessionPath(id)}/metrics`
const session = (id: string, name: string, state: Session['state'] = 'OPEN'): Session => ({
  id, name, state, description: '', publicSlug: `${name.toLowerCase().replaceAll(' ', '-')}`,
  startsAt: null, endsAt: null, openedAt: null, closedAt: null,
  createdAt: '2026-09-25T00:00:00Z', updatedAt: '2026-09-25T00:00:00Z',
})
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

function page(path: string) {
  const queryClient = new QueryClient({ defaultOptions: { queries: { retry: false } } })
  const router = createAppRouter(createMemoryHistory({ initialEntries: [path] }))
  render(<QueryClientProvider client={queryClient}><RouterProvider router={router} /></QueryClientProvider>)
  return { router }
}

beforeEach(() => {
  paths = []
  reply = (path) => path === sessionPath(firstID) ? { body: session(firstID, 'First Cafe') }
    : path === metricsPath(firstID) ? { body: populated }
      : path.endsWith('/photos?limit=12&visible=1') ? { body: { items: [], nextCursor: null } }
        : { status: 404, body: { error: { message: 'Not found' } } }
  vi.stubGlobal('fetch', vi.fn(async (path: string, init?: RequestInit) => {
    paths.push(path)
    expect(init?.credentials).toBe('include')
    const result = await reply(path)
    return new Response(JSON.stringify(result.body), { status: result.status ?? 200, headers: { 'Content-Type': 'application/json' } })
  }))
})

afterEach(() => { cleanup(); vi.useRealTimers(); vi.unstubAllGlobals(); vi.restoreAllMocks() })

it('opens the selected session dashboard from management and shows every metric with the photo carousel', async () => {
  const user = userEvent.setup()
  page(`/admin/sessions/${firstID}`)
  await user.click(await screen.findByRole('link', { name: 'Live metrics →' }))
  expect(await screen.findByRole('heading', { name: 'First Cafe' })).toBeInTheDocument()
  expect(paths).toContain(metricsPath(firstID))
  const card = (title: string) => screen.getByRole('heading', { name: title }).closest('article')!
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
  expect(await screen.findByRole('heading', { name: 'Live challenge photos' })).toBeInTheDocument()
  expect(screen.queryByRole('navigation', { name: 'Session management' })).not.toBeInTheDocument()
  await user.click(screen.getByRole('link', { name: '← Session management' }))
  expect(await screen.findByRole('link', { name: 'Manage menu →' })).toBeInTheDocument()

})

it('shows empty historical metrics and eligible photo state after session close', async () => {
  reply = (path) => path === sessionPath(firstID) ? { body: session(firstID, 'First Cafe', 'CLOSED') }
    : path === metricsPath(firstID) ? { body: empty }
      : { body: { items: [], nextCursor: null } }
  page(`/admin/sessions/${firstID}/metrics`)
  expect(await screen.findByText(/The cafe is just getting started/)).toBeInTheDocument()
  expect(screen.getAllByText('No one yet')).toHaveLength(7)
  expect(screen.getByText('No drinks made yet.')).toBeInTheDocument()
  expect(screen.getByText('No credits spent yet.')).toBeInTheDocument()
  expect(screen.getByText('No timed drinks made yet.')).toBeInTheDocument()
  expect(screen.getByText('No orders placed yet.')).toBeInTheDocument()
  expect(screen.getByText('closed')).toBeInTheDocument()
  expect(await screen.findByText(/This session is closed/)).toBeInTheDocument()
})

it('refreshes metrics every five visible seconds, pauses while hidden, resumes immediately, and stops on exit', async () => {
  const visibility = vi.spyOn(document, 'visibilityState', 'get').mockReturnValue('visible')
  vi.useFakeTimers({ toFake: ['setInterval', 'clearInterval'] })
  let drinksMade = 0
  reply = (path) => path === sessionPath(firstID) ? { body: session(firstID, 'First Cafe') }
    : path === metricsPath(firstID) ? { body: { ...populated, drinksMade, totalCreditsSpent: drinksMade, averageDrinkMakeSeconds: drinksMade === 0 ? null : drinksMade * 60 } }
      : { body: { items: [], nextCursor: null } }
  const { router } = page(`/admin/sessions/${firstID}/metrics`)
  expect(await screen.findByRole('heading', { name: 'Drinks made' })).toBeInTheDocument()
  drinksMade = 1
  await act(async () => { await vi.advanceTimersByTimeAsync(5000) })
  await waitFor(() => expect(within(screen.getByRole('heading', { name: 'Drinks made' }).closest('article')!).getByText('1')).toBeInTheDocument())
  expect(within(screen.getByRole('heading', { name: 'Total credits spent' }).closest('article')!).getByRole('group', { name: '1 credit' })).toBeInTheDocument()
  expect(within(screen.getByRole('heading', { name: 'Average drink-making time' }).closest('article')!).getByRole('group', { name: '1m 0s' })).toBeInTheDocument()
  const reads = paths.filter((path) => path === metricsPath(firstID)).length
  visibility.mockReturnValue('hidden')
  fireEvent(document, new Event('visibilitychange'))
  drinksMade = 2
  await act(async () => { await vi.advanceTimersByTimeAsync(10000) })
  expect(paths.filter((path) => path === metricsPath(firstID))).toHaveLength(reads)
  visibility.mockReturnValue('visible')
  fireEvent(document, new Event('visibilitychange'))
  await waitFor(() => expect(within(screen.getByRole('heading', { name: 'Drinks made' }).closest('article')!).getByText('2')).toBeInTheDocument())
  await act(async () => { await router.navigate({ to: '/admin/sessions' }) })
  const afterLeaving = paths.filter((path) => path === metricsPath(firstID)).length
  await act(async () => { await vi.advanceTimersByTimeAsync(10000) })
  expect(paths.filter((path) => path === metricsPath(firstID))).toHaveLength(afterLeaving)
})

it('retains metrics after a refresh error and recovers with retry', async () => {
  const user = userEvent.setup()
  let fail = false
  reply = (path) => path === sessionPath(firstID) ? { body: session(firstID, 'First Cafe') }
    : path === metricsPath(firstID) && fail ? { status: 503, body: { error: { message: 'Metrics unavailable' } } }
      : path === metricsPath(firstID) ? { body: populated }
        : { body: { items: [], nextCursor: null } }
  page(`/admin/sessions/${firstID}/metrics`)
  expect(await screen.findByRole('group', { name: '1,250 credits' })).toBeInTheDocument()
  fail = true
  await user.click(screen.getByRole('button', { name: 'Refresh now' }))
  expect(await screen.findByRole('alert')).toHaveTextContent('Metrics unavailable')
  expect(screen.getByRole('group', { name: '1,250 credits' })).toBeInTheDocument()
  fail = false
  await user.click(screen.getByRole('button', { name: 'Try again' }))
  await waitFor(() => expect(screen.queryByRole('alert')).not.toBeInTheDocument())
})

it('offers retry for initial failure and redirects expired admin auth', async () => {
  const user = userEvent.setup()
  let status = 503
  reply = (path) => path === sessionPath(firstID) ? { body: session(firstID, 'First Cafe') }
    : path === metricsPath(firstID) && status ? { status, body: { error: { message: 'Metrics unavailable' } } }
      : path === metricsPath(firstID) ? { body: populated }
        : { body: { items: [], nextCursor: null } }
  page(`/admin/sessions/${firstID}/metrics`)
  expect(await screen.findByText('We couldn\'t load this page.')).toBeInTheDocument()
  status = 0
  await user.click(screen.getByRole('button', { name: 'Try again' }))
  expect(await screen.findByRole('group', { name: '1,250 credits' })).toBeInTheDocument()
  cleanup()
  reply = (path) => path === sessionPath(firstID) ? { body: session(firstID, 'First Cafe') }
    : { status: 401, body: { error: { message: 'Invalid session' } } }
  const { router } = page(`/admin/sessions/${firstID}/metrics`)
  expect(await screen.findByRole('heading', { name: 'Host sign in' })).toBeInTheDocument()
  expect(router.state.location.pathname).toBe('/admin/login')
})

it('never shows the previous session while another session is loading', async () => {
  let release!: (result: Reply) => void
  reply = (path) => path === sessionPath(firstID) ? { body: session(firstID, 'First Cafe') }
    : path === metricsPath(firstID) ? { body: populated }
      : path === sessionPath(secondID) ? { body: session(secondID, 'Second Cafe', 'CLOSED') }
        : path === metricsPath(secondID) ? new Promise<Reply>((resolve) => { release = resolve })
          : { body: { items: [], nextCursor: null } }
  const { router } = page(`/admin/sessions/${firstID}/metrics`)
  expect(await screen.findByRole('group', { name: '1,250 credits' })).toBeInTheDocument()
  await act(async () => { await router.navigate({ to: '/admin/sessions/$sessionId/metrics', params: { sessionId: secondID } }) })
  await waitFor(() => expect(paths).toContain(metricsPath(secondID)))
  expect(screen.queryByRole('group', { name: '1,250 credits' })).not.toBeInTheDocument()
  await act(async () => { release({ body: { ...empty, richestParticipant: { displayName: 'Morgan', balance: 10 } } }) })
  expect(await screen.findByText('Morgan')).toBeInTheDocument()
  expect(screen.getByRole('heading', { name: 'Second Cafe' })).toBeInTheDocument()
  expect(screen.getByText('closed')).toBeInTheDocument()
})

it('keeps session management reachable while the session request is loading or fails', async () => {
  let release!: (result: Reply) => void
  reply = (path) => path === sessionPath(firstID) ? new Promise<Reply>((resolve) => { release = resolve }) : { body: empty }
  page(`/admin/sessions/${firstID}/metrics`)
  const back = await screen.findByRole('link', { name: '← Session management' })
  expect(back).toHaveAttribute('href', `/admin/sessions/${firstID}`)
  expect(screen.queryByRole('link', { name: 'Manage menu →' })).not.toBeInTheDocument()
  await act(async () => release({ status: 503, body: { error: { message: 'Session unavailable' } } }))
  expect(await screen.findByText('Session unavailable')).toBeInTheDocument()
  expect(screen.getByRole('link', { name: '← Session management' })).toHaveAttribute('href', `/admin/sessions/${firstID}`)
  expect(screen.queryByRole('link', { name: 'Manage menu →' })).not.toBeInTheDocument()
})
