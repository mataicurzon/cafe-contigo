import { afterEach, beforeEach, expect, it, vi } from 'vitest'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { createMemoryHistory, RouterProvider } from '@tanstack/react-router'
import { cleanup, render, screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { createAppRouter } from './routeTree'
import type { ParticipantSummary, Session } from './api'

const sessionID = '11111111-1111-1111-1111-111111111111'
const participantID = '22222222-2222-2222-2222-222222222222'
const sessionPath = `/api/admin/sessions/${sessionID}`
const listPath = `${sessionPath}/participants`
const personPath = `${listPath}/${participantID}`
const session: Session = {
  id: sessionID, name: 'Sunday Cafe', description: '', publicSlug: 'sunday-cafe', state: 'OPEN',
  startsAt: null, endsAt: null, openedAt: null, closedAt: null,
  createdAt: '2026-09-25T00:00:00Z', updatedAt: '2026-09-25T00:00:00Z',
}
const person: ParticipantSummary = {
  id: participantID, displayName: 'Alex Doe', isActive: true, balance: 10,
  challengeCompletionCount: 2, orderCount: 3,
  joinedAt: '2026-09-25T00:00:00Z', lastSeenAt: '2026-09-25T01:00:00Z',
}

type Reply = { status?: number; body?: unknown }
let requests: Array<{ path: string; method: string; body: unknown }>
let reply: (path: string, method: string, body: unknown) => Reply | Promise<Reply>

function page() {
  const queryClient = new QueryClient({ defaultOptions: { queries: { retry: false }, mutations: { retry: false } } })
  const router = createAppRouter(createMemoryHistory({ initialEntries: [`/admin/sessions/${sessionID}/participants`] }))
  render(<QueryClientProvider client={queryClient}><RouterProvider router={router} /></QueryClientProvider>)
  return { queryClient, router }
}

beforeEach(() => {
  requests = []
  reply = () => ({ status: 404, body: { error: { message: 'Not found' } } })
  vi.stubGlobal('fetch', vi.fn(async (input: string, init?: RequestInit) => {
    const path = input
    const method = init?.method ?? 'GET'
    const body = init?.body ? JSON.parse(String(init.body)) as unknown : null
    requests.push({ path, method, body })
    expect(init?.credentials).toBe('include')
    const result = await reply(path, method, body)
    return new Response(result.body === undefined ? null : JSON.stringify(result.body), {
      status: result.status ?? 200,
      headers: result.body === undefined ? undefined : { 'Content-Type': 'application/json' },
    })
  }))
})

afterEach(() => { cleanup(); vi.unstubAllGlobals(); vi.restoreAllMocks() })

it('starts each participant collapsed and expands cards independently with keyboard access', async () => {
  const user = userEvent.setup()
  reply = (path) => path === sessionPath ? { body: session } : path === listPath ? { body: [person, { ...person, id: 'other', displayName: 'Blair' }] } : { status: 404 }
  page()
  const alex = (await screen.findByRole('heading', { name: 'Alex Doe' })).closest('article')!
  const blair = screen.getByRole('heading', { name: 'Blair' }).closest('article')!
  const toggle = within(alex).getByRole('button', { name: 'Show details for Alex Doe' })
  expect(toggle).toHaveAttribute('aria-expanded', 'false')
  expect(within(alex).queryByText('Joined')).not.toBeInTheDocument()
  expect(within(alex).queryByRole('button', { name: 'Edit name' })).not.toBeInTheDocument()
  expect(requests.some(({ path }) => path.endsWith('/challenge-responses') || path.endsWith('/ledger-adjustments'))).toBe(false)
  toggle.focus()
  await user.keyboard('{Enter}')
  expect(toggle).toHaveAttribute('aria-expanded', 'true')
  expect(within(alex).getByText('Joined')).toBeInTheDocument()
  expect(within(blair).queryByText('Joined')).not.toBeInTheDocument()
  await user.click(within(alex).getByRole('button', { name: 'Hide details for Alex Doe' }))
  expect(within(alex).queryByText('Joined')).not.toBeInTheDocument()
})

it('loads challenge counts and every submitted response on demand, then refreshes them', async () => {
  const user = userEvent.setup()
  const responsePath = `${personPath}/challenge-responses`
  let count = 3
  reply = (path) => path === sessionPath ? { body: { ...session, state: 'CLOSED' } } : path === listPath ? { body: [person] } : path === responsePath ? { body: [
    { challengeID: 'none', challengeTitle: 'Help clean up', evidenceType: 'NONE', completionCount: count },
    { challengeID: 'text', challengeTitle: 'Meet someone', evidenceType: 'TEXT', completionCount: 2, responses: [
      { id: 'new', completedAt: '2026-09-25T02:00:00Z', response: { text: 'I met Blair.\nWe both like coffee.' }, photoAssetID: null },
      { id: 'old', completedAt: '2026-09-25T01:00:00Z', response: { text: 'I met Sam.' }, photoAssetID: null },
    ] },
    { challengeID: 'photo', challengeTitle: 'Take a photo', evidenceType: 'PHOTO', completionCount: 1, responses: [
      { id: 'picture', completedAt: '2026-09-25T02:00:00Z', response: {}, photoAssetID: 'asset-1', photoHidden: true },
    ] },
    { challengeID: 'both', challengeTitle: 'Share a memory', evidenceType: 'TEXT_AND_PHOTO', completionCount: 1, responses: [
      { id: 'deleted', completedAt: '2026-09-25T02:00:00Z', response: { text: 'A lovely cafe.' }, photoAssetID: null, photoUnavailable: true },
    ] },
  ] } : { status: 404 }
  page()
  const card = (await screen.findByRole('heading', { name: 'Alex Doe' })).closest('article')!
  await user.click(within(card).getByRole('button', { name: 'Show details for Alex Doe' }))
  expect(requests.filter(({ path }) => path === responsePath)).toHaveLength(0)
  await user.click(within(card).getByRole('button', { name: 'View challenge responses' }))
  const history = await screen.findByRole('region', { name: 'Challenge responses for Alex Doe' })
  expect(await within(history).findByText('Completed 3 times')).toBeInTheDocument()
  expect(within(history).getByText('I met Sam.')).toBeInTheDocument()
  expect(within(history).getByText(/We both like coffee/)).toBeInTheDocument()
  expect(within(history).getByText('A lovely cafe.')).toBeInTheDocument()
  expect(within(history).getByText('Photo unavailable.')).toBeInTheDocument()
  expect(within(history).getByText('Photo hidden from guests.')).toBeInTheDocument()
  expect(within(history).getByAltText('Photo response for Take a photo')).toHaveAttribute('src', `${sessionPath}/assets/asset-1/preview`)
  expect(within(history).getByRole('link', { name: /View full photo/ })).toHaveAttribute('href', `${sessionPath}/assets/asset-1/content`)
  count = 4
  await user.click(screen.getByRole('button', { name: 'Refresh' }))
  expect(await within(history).findByText('Completed 4 times')).toBeInTheDocument()
  await user.click(within(card).getByRole('button', { name: 'Hide challenge responses' }))
  expect(screen.queryByRole('region', { name: 'Challenge responses for Alex Doe' })).not.toBeInTheDocument()
})

it('shows response loading and errors, retries, and handles an empty history', async () => {
  const user = userEvent.setup()
  let finish!: (result: Reply) => void
  let fail = true
  reply = (path) => path === sessionPath ? { body: session } : path === listPath ? { body: [person] } : path === `${personPath}/challenge-responses` ? fail ? new Promise<Reply>((resolve) => { finish = resolve }) : { body: [] } : { status: 404 }
  page()
  const card = (await screen.findByRole('heading', { name: 'Alex Doe' })).closest('article')!
  await user.click(within(card).getByRole('button', { name: 'Show details for Alex Doe' }))
  await user.click(within(card).getByRole('button', { name: 'View challenge responses' }))
  expect(await screen.findByText('Loading challenge responses…')).toBeInTheDocument()
  finish({ status: 500, body: { error: { message: 'Responses unavailable' } } })
  expect(await screen.findByText('Responses unavailable')).toBeInTheDocument()
  fail = false
  await user.click(within(card).getByRole('button', { name: 'Try again' }))
  expect(await screen.findByText('No challenges completed yet.')).toBeInTheDocument()
})

it('adds, renames, deactivates, reactivates, credits, and debits from the participant screen', async () => {
  const user = userEvent.setup()
  const confirm = vi.spyOn(window, 'confirm').mockReturnValueOnce(false).mockReturnValue(true)
  let list = [person]
  reply = (path, method, body) => {
    if (path === sessionPath) return { body: session }
    if (path === listPath && method === 'GET') return { body: list }
    if (path === listPath && method === 'POST') {
      const created = { ...person, id: '33333333-3333-3333-3333-333333333333', displayName: (body as { displayName: string }).displayName, balance: 0, challengeCompletionCount: 0, orderCount: 0 }
      list = [...list, created]
      return { status: 201, body: created }
    }
    if (path === personPath && method === 'PATCH') {
      list = list.map((item) => item.id === participantID ? { ...item, displayName: (body as { displayName: string }).displayName } : item)
      return { body: list[0] }
    }
    if (path === `${personPath}/deactivate` || path === `${personPath}/reactivate`) {
      list = list.map((item) => item.id === participantID ? { ...item, isActive: path.endsWith('/reactivate') } : item)
      return { body: list[0] }
    }
    if (path === `${personPath}/ledger-adjustments`) {
      const adjustment = body as { amount: number; note: string }
      list = list.map((item) => item.id === participantID ? { ...item, balance: item.balance + adjustment.amount } : item)
      return { status: 201, body: { ledgerEntry: { id: 'entry', amount: adjustment.amount, note: adjustment.note, reason: 'ADMIN_ADJUSTMENT', createdAt: '2026-09-25T02:00:00Z' }, balance: list[0].balance } }
    }
    return { status: 404 }
  }
  page()
  let card = (await screen.findByRole('heading', { name: 'Alex Doe' })).closest('article')!
  await user.click(within(card).getByRole('button', { name: 'Show details for Alex Doe' }))
  expect(within(card).getByText('Orders').nextElementSibling).toHaveTextContent('3')
  expect(within(card).getByText('Challenges completed').nextElementSibling).toHaveTextContent('2')
  expect(within(card).getByText('Active')).toBeInTheDocument()
  await user.type(screen.getByLabelText('Participant name *'), '  Sam   Lee  ')
  await user.click(screen.getByRole('button', { name: 'Add participant' }))
  expect(await screen.findByRole('heading', { name: 'Sam Lee' })).toBeInTheDocument()
  expect(requests.find((request) => request.method === 'POST')).toMatchObject({ path: listPath, body: { displayName: 'Sam Lee' } })

  await user.click(within(card).getByRole('button', { name: 'Edit name' }))
  await user.clear(screen.getByLabelText('Name for Alex Doe'))
  await user.type(screen.getByLabelText('Name for Alex Doe'), 'Alex Rivera')
  await user.click(screen.getByRole('button', { name: 'Save name' }))
  card = (await screen.findByRole('heading', { name: 'Alex Rivera' })).closest('article')!
  expect(requests.find((request) => request.method === 'PATCH')).toMatchObject({ path: personPath, body: { displayName: 'Alex Rivera' } })

  await user.click(within(card).getByRole('button', { name: 'Deactivate' }))
  expect(requests.filter((request) => request.path.endsWith('/deactivate'))).toHaveLength(0)
  await user.click(within(card).getByRole('button', { name: 'Deactivate' }))
  expect(await within(card).findByText('Inactive')).toBeInTheDocument()
  expect(confirm).toHaveBeenCalledWith(expect.stringContaining('Alex Rivera'))
  await user.click(within(card).getByRole('button', { name: 'Reactivate' }))
  expect(await within(card).findByText('Active')).toBeInTheDocument()

  await user.click(within(card).getByRole('button', { name: 'Adjust balance' }))
  await user.type(screen.getByLabelText('Amount for Alex Rivera'), '+5')
  await user.type(screen.getByLabelText('Reason note *'), ' Bonus points ')
  expect(screen.getByText(/Resulting balance:/)).toHaveTextContent('15')
  await user.click(screen.getByRole('button', { name: 'Apply adjustment' }))
  await waitFor(() => expect(within(card).getByText('Balance').nextElementSibling).toHaveTextContent('15'))
  expect(requests.filter((request) => request.path.endsWith('/ledger-adjustments')).at(-1)?.body).toEqual({ amount: 5, note: 'Bonus points' })

  await user.click(within(card).getByRole('button', { name: 'Adjust balance' }))
  await user.type(screen.getByLabelText('Amount for Alex Rivera'), '-4')
  await user.type(screen.getByLabelText('Reason note *'), 'Correction')
  expect(screen.getByText(/Resulting balance:/)).toHaveTextContent('11')
  confirm.mockReturnValueOnce(false)
  await user.click(screen.getByRole('button', { name: 'Apply adjustment' }))
  expect(requests.filter((request) => request.path.endsWith('/ledger-adjustments'))).toHaveLength(1)
  await user.click(screen.getByRole('button', { name: 'Apply adjustment' }))
  await waitFor(() => expect(within(card).getByText('Balance').nextElementSibling).toHaveTextContent('11'))
  expect(confirm).toHaveBeenCalledWith(expect.stringContaining('New balance: 11'))
  expect(requests.filter((request) => request.path.endsWith('/ledger-adjustments')).at(-1)?.body).toEqual({ amount: -4, note: 'Correction' })
  expect(requests.filter((request) => request.path === listPath && request.method === 'GET').length).toBeGreaterThanOrEqual(7)
})

it('keeps corrections available when closed and hides mutation controls in draft', async () => {
  const user = userEvent.setup()
  let state: Session['state'] = 'CLOSED'
  let current = person
  reply = (path, method, body) => {
    if (path === sessionPath) return { body: { ...session, state } }
    if (path === listPath) return { body: [current] }
    if (path === personPath && method === 'PATCH') {
      current = { ...current, displayName: (body as { displayName: string }).displayName }
      return { body: current }
    }
    if (path === `${personPath}/ledger-adjustments`) {
      current = { ...current, balance: current.balance + (body as { amount: number }).amount }
      return { status: 201, body: { ledgerEntry: { id: 'entry', amount: 1, reason: 'ADMIN_ADJUSTMENT' }, balance: current.balance } }
    }
    return { status: 404 }
  }
  const { queryClient } = page()
  const card = (await screen.findByRole('heading', { name: 'Alex Doe' })).closest('article')!
  await user.click(within(card).getByRole('button', { name: 'Show details for Alex Doe' }))
  expect(screen.getByText(/cannot add participants/)).toBeInTheDocument()
  expect(screen.queryByLabelText('Participant name *')).not.toBeInTheDocument()
  expect(within(card).getByRole('button', { name: 'Edit name' })).toBeInTheDocument()
  expect(within(card).getByRole('button', { name: 'Adjust balance' })).toBeInTheDocument()
  await user.click(within(card).getByRole('button', { name: 'Edit name' }))
  await user.clear(screen.getByLabelText('Name for Alex Doe'))
  await user.type(screen.getByLabelText('Name for Alex Doe'), 'Alex Closed')
  await user.click(screen.getByRole('button', { name: 'Save name' }))
  expect(await screen.findByRole('heading', { name: 'Alex Closed' })).toBeInTheDocument()
  await user.click(within(card).getByRole('button', { name: 'Adjust balance' }))
  await user.type(screen.getByLabelText('Amount for Alex Closed'), '1')
  await user.type(screen.getByLabelText('Reason note *'), 'After close')
  await user.click(screen.getByRole('button', { name: 'Apply adjustment' }))
  await waitFor(() => expect(within(card).getByText('Balance').nextElementSibling).toHaveTextContent('11'))
  await user.click(within(card).getByRole('button', { name: 'Edit name' }))
  expect(screen.getByLabelText('Name for Alex Closed')).toBeInTheDocument()
  state = 'DRAFT'
  await queryClient.invalidateQueries({ queryKey: ['admin', 'session', sessionID] })
  await waitFor(() => expect(screen.getByText(/changes are unavailable/)).toBeInTheDocument())
  expect(within(card).queryByRole('button', { name: 'Edit name' })).not.toBeInTheDocument()
  expect(screen.queryByLabelText('Name for Alex Closed')).not.toBeInTheDocument()
})

it('shows note-backed ledger history after a session closes', async () => {
  const user = userEvent.setup()
  reply = (path) => path === sessionPath ? { body: { ...session, state: 'CLOSED' } }
    : path === listPath ? { body: [person] }
      : path === `${personPath}/ledger-adjustments` ? { body: [
        { id: 'entry-2', amount: -3, reason: 'ADMIN_ADJUSTMENT', note: 'Corrected duplicate reward', createdAt: '2026-09-25T03:00:00Z' },
        { id: 'entry-1', amount: 10, reason: 'CHALLENGE_REWARD', note: '', createdAt: '2026-09-25T02:00:00Z' },
      ] } : { status: 404 }
  page()
  const card = (await screen.findByRole('heading', { name: 'Alex Doe' })).closest('article')!
  await user.click(within(card).getByRole('button', { name: 'Show details for Alex Doe' }))
  await user.click(within(card).getByRole('button', { name: 'View ledger' }))
  expect(await within(card).findByText('Corrected duplicate reward')).toBeInTheDocument()
  expect(within(card).getByText('-3')).toBeInTheDocument()
  expect(within(card).getByText('+10')).toBeInTheDocument()
  expect(requests.filter((request) => request.path === `${personPath}/ledger-adjustments` && request.method === 'GET')).toHaveLength(1)
})

it('does not submit a pending participant creation twice', async () => {
  const user = userEvent.setup()
  let finish!: (result: Reply) => void
  let list: ParticipantSummary[] = []
  reply = (path, method) => {
    if (path === sessionPath) return { body: session }
    if (path === listPath && method === 'GET') return { body: list }
    if (path === listPath && method === 'POST') return new Promise<Reply>((resolve) => { finish = resolve })
    return { status: 404 }
  }
  page()
  await screen.findByText('No participants yet')
  await user.type(screen.getByLabelText('Participant name *'), 'Alex')
  await user.click(screen.getByRole('button', { name: 'Add participant' }))
  await waitFor(() => expect(requests.filter((request) => request.path === listPath && request.method === 'POST')).toHaveLength(1))
  await user.click(screen.getByRole('button', { name: 'Adding…' }))
  expect(requests.filter((request) => request.path === listPath && request.method === 'POST')).toHaveLength(1)
  list = [{ ...person, displayName: 'Alex' }]
  finish({ status: 201, body: list[0] })
  expect(await screen.findByRole('heading', { name: 'Alex' })).toBeInTheDocument()
})

it('validates adjustment fields and keeps drafts after server conflicts', async () => {
  const user = userEvent.setup()
  vi.spyOn(window, 'confirm').mockReturnValue(true)
  reply = (path, method) => path === sessionPath ? { body: session } : path === listPath && method === 'GET' ? { body: [person] }
    : { status: 409, body: { error: { code: 'CONFLICT', message: 'Name already exists' } } }
  page()
  const card = (await screen.findByRole('heading', { name: 'Alex Doe' })).closest('article')!
  await user.click(within(card).getByRole('button', { name: 'Show details for Alex Doe' }))
  await user.click(screen.getByRole('button', { name: 'Add participant' }))
  expect(screen.getByRole('alert')).toHaveTextContent('Enter a name')
  await user.type(screen.getByLabelText('Participant name *'), 'Blair')
  await user.click(screen.getByRole('button', { name: 'Add participant' }))
  expect(await screen.findByText('Name already exists')).toBeInTheDocument()
  expect(screen.getByLabelText('Participant name *')).toHaveValue('Blair')
  await user.click(within(card).getByRole('button', { name: 'Edit name' }))
  await user.clear(screen.getByLabelText('Name for Alex Doe'))
  await user.click(screen.getByRole('button', { name: 'Save name' }))
  expect(within(card).getByRole('alert')).toHaveTextContent('Enter a name')
  await user.type(screen.getByLabelText('Name for Alex Doe'), 'Blair')
  await user.click(screen.getByRole('button', { name: 'Save name' }))
  expect(await within(card).findByText('Name already exists')).toBeInTheDocument()
  expect(screen.getByLabelText('Name for Alex Doe')).toHaveValue('Blair')

  await user.click(within(card).getByRole('button', { name: 'Adjust balance' }))
  await user.type(screen.getByLabelText('Amount for Alex Doe'), '-11')
  await user.type(screen.getByLabelText('Reason note *'), 'Correction')
  expect(screen.getByText(/Resulting balance:/)).toHaveTextContent('-1')
  await user.click(screen.getByRole('button', { name: 'Apply adjustment' }))
  expect(within(card).getByRole('alert')).toHaveTextContent('negative')
  expect(requests.filter((request) => request.path.endsWith('/ledger-adjustments'))).toHaveLength(0)
  await user.clear(screen.getByLabelText('Amount for Alex Doe'))
  await user.type(screen.getByLabelText('Amount for Alex Doe'), '-2')
  await user.click(screen.getByRole('button', { name: 'Apply adjustment' }))
  expect(await within(card).findByText('Name already exists')).toBeInTheDocument()
  expect(screen.getByLabelText('Amount for Alex Doe')).toHaveValue('-2')
  expect(screen.getByLabelText('Reason note *')).toHaveValue('Correction')
})

it('refreshes an empty list, shows load errors, and redirects after unauthorized access', async () => {
  const user = userEvent.setup()
  let list: ParticipantSummary[] = []
  let listStatus = 200
  reply = (path) => path === sessionPath ? { body: session }
    : path === listPath ? listStatus === 200 ? { body: list } : { status: listStatus, body: { error: { message: 'Participants unavailable' } } }
      : { status: 404 }
  const { router } = page()
  expect(await screen.findByText('No participants yet')).toBeInTheDocument()
  list = [person]
  await user.click(screen.getByRole('button', { name: 'Refresh' }))
  expect(await screen.findByRole('heading', { name: 'Alex Doe' })).toBeInTheDocument()
  listStatus = 500
  await user.click(screen.getByRole('button', { name: 'Refresh' }))
  expect(await screen.findByText('Participants unavailable')).toBeInTheDocument()
  listStatus = 401
  await user.click(screen.getByRole('button', { name: 'Try again' }))
  await waitFor(() => expect(router.state.location.pathname).toBe('/admin/login'))
})
