import { afterEach, beforeEach, expect, it, vi } from 'vitest'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { createMemoryHistory, RouterProvider } from '@tanstack/react-router'
import { cleanup, fireEvent, render, screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { createAppRouter } from './routeTree'
import { rememberGuestSession } from './guestSession'
import type { ParticipantChallenge } from './api'

const sessionID = '11111111-1111-1111-1111-111111111111'
const challengeID = '22222222-2222-2222-2222-222222222222'
const reference = { sessionID, publicSlug: 'sunday-cafe' }
const challenge: ParticipantChallenge = {
  id: challengeID, title: 'Say hello', description: 'Meet someone new', rewardAmount: 5,
  evidenceType: 'NONE', repeatPolicy: 'ONCE_PER_PARTICIPANT', completed: false,
}
const listPath = `/api/sessions/${sessionID}/challenges`
const contextPath = `/api/sessions/${sessionID}/me`
const completionPath = `${listPath}/${challengeID}/completions`
const historyPath = `${listPath}/completions/mine`
type Reply = { status?: number; body: unknown }
let requests: Array<{ path: string; method: string; body: unknown; headers: Headers }>
let reply: (path: string, method: string, body: unknown) => Reply | Promise<Reply>

function page(path = '/app/challenges') {
  const queryClient = new QueryClient({ defaultOptions: { queries: { retry: false }, mutations: { retry: false } } })
  const router = createAppRouter(createMemoryHistory({ initialEntries: [path] }))
  render(<QueryClientProvider client={queryClient}><RouterProvider router={router} /></QueryClientProvider>)
  return { router, queryClient }
}

beforeEach(() => {
  window.localStorage.clear()
  Object.defineProperty(URL, 'createObjectURL', { configurable: true, value: vi.fn(() => 'blob:photo-preview') })
  Object.defineProperty(URL, 'revokeObjectURL', { configurable: true, value: vi.fn() })
  requests = []
  reply = (path) => path === listPath ? { body: [challenge] } : { body: {
    session: { id: sessionID, name: 'Sunday Cafe', state: 'OPEN' },
    participant: { id: 'participant-1', displayName: 'Alex' }, balance: 0, activeOrderCount: 0,
  } }
  vi.stubGlobal('fetch', vi.fn(async (path: string, init?: RequestInit) => {
    const method = init?.method ?? 'GET'
    const body = init?.body instanceof FormData ? init.body : init?.body ? JSON.parse(String(init.body)) as unknown : null
    const headers = new Headers(init?.headers)
    requests.push({ path, method, body, headers })
    expect(init?.credentials).toBe('include')
    const result = await reply(path, method, body)
    return new Response(JSON.stringify(result.body), { status: result.status ?? 200, headers: { 'Content-Type': 'application/json' } })
  }))
})

afterEach(() => { cleanup(); vi.unstubAllGlobals() })

it('completes a one-shot challenge once, refreshes the balance, and restores status on reentry', async () => {
  const user = userEvent.setup()
  rememberGuestSession(reference)
  let completed = false
  let balance = 0
  reply = (path, method) => {
    if (path === listPath) return { body: [{ ...challenge, completed }] }
    if (path === contextPath) return { body: { session: { id: sessionID, name: 'Sunday Cafe', state: 'OPEN' }, participant: { id: 'participant-1', displayName: 'Alex' }, balance, activeOrderCount: 0 } }
    if (path === completionPath && method === 'POST') {
      completed = true; balance = 5
      return { status: 201, body: { completion: { id: 'completion-1', completedAt: '2026-09-25T00:00:00Z' }, ledgerEntry: { id: 'ledger-1', amount: 5 }, balance } }
    }
    return { status: 404, body: { error: { message: 'Not found' } } }
  }
  const { router } = page()
  const link = await screen.findByRole('link', { name: /Say hello/ })
  expect(link).toHaveTextContent('5 points')
  await user.click(link)
  expect(await screen.findByRole('heading', { name: 'Say hello' })).toBeInTheDocument()
  await user.click(screen.getByRole('button', { name: 'Complete challenge' }))
  const dialog = await screen.findByRole('dialog', { name: 'Challenge complete!' })
  expect(router.state.location.pathname).toBe('/app/challenges')
  expect(dialog).toHaveTextContent('You earned 5 points. Your balance is 5.')
  expect(within(dialog).getByRole('button', { name: 'Keep exploring' })).toHaveFocus()
  await user.tab()
  expect(dialog).toContainElement(document.activeElement as HTMLElement)
  await user.click(within(dialog).getByRole('button', { name: 'Keep exploring' }))
  await waitFor(() => expect(screen.queryByRole('dialog')).not.toBeInTheDocument())
  expect(await screen.findByRole('link', { name: /Say hello/ })).toHaveTextContent('Completed')
  expect(screen.queryByRole('button', { name: 'Complete challenge' })).not.toBeInTheDocument()
  expect(requests.filter((request) => request.method === 'POST').map(({ path, method, body }) => ({ path, method, body }))).toEqual([{ path: completionPath, method: 'POST', body: { response: {} } }])
  await user.click(within(screen.getByRole('navigation', { name: 'Guest navigation' })).getByRole('link', { name: 'Dashboard' }))
  await waitFor(() => expect(within(screen.getByText('Your balance').closest('div')!).getByText('5')).toBeInTheDocument())
  router.history.back()
  await waitFor(() => expect(router.state.location.pathname).toBe('/app/challenges'))
  expect(await screen.findByRole('heading', { name: 'Challenges' })).toBeInTheDocument()
  expect(screen.queryByRole('dialog')).not.toBeInTheDocument()
  cleanup()
  page(`/app/challenges/${challengeID}`)
  expect(await screen.findByText(/You’ve completed this challenge/)).toBeInTheDocument()
  expect(screen.queryByRole('button', { name: 'Complete challenge' })).not.toBeInTheDocument()
})

it('validates text and displays a duplicate completion error', async () => {
  const user = userEvent.setup()
  rememberGuestSession(reference)
  let completed = false
  reply = (path, method) => {
    if (path === listPath) return { body: [{ ...challenge, evidenceType: 'TEXT', completed }] }
    if (path === completionPath && method === 'POST') {
      completed = true
      return { status: 422, body: { error: { message: 'one-shot challenge already completed' } } }
    }
    return { body: { session: { id: sessionID, name: 'Sunday Cafe', state: 'OPEN' }, participant: { id: 'participant-1', displayName: 'Alex' }, balance: 5, activeOrderCount: 0 } }
  }
  page(`/app/challenges/${challengeID}`)
  const button = await screen.findByRole('button', { name: 'Complete challenge' })
  await user.click(button)
  expect(screen.getByRole('alert')).toHaveTextContent('Add a response')
  expect(requests.filter((request) => request.method === 'POST')).toHaveLength(0)
  await user.type(screen.getByLabelText('Your response'), '  Nice to meet you  ')
  await user.click(button)
  expect(requests.filter((request) => request.method === 'POST')[0].body).toEqual({ response: { text: 'Nice to meet you' } })
  expect(await screen.findByText(/You’ve completed this challenge/)).toBeInTheDocument()
  expect(screen.getByRole('alert')).toHaveTextContent('one-shot challenge already completed')
  expect(requests.filter((request) => request.method === 'POST')).toHaveLength(1)
})

it('uploads one photo with a browser-generated multipart boundary and an idempotency key', async () => {
  const user = userEvent.setup()
  rememberGuestSession(reference)
  let finishUpload!: (result: Reply) => void
  let completed = false
  const upload = new Promise<Reply>((resolve) => { finishUpload = resolve })
  reply = (path, method) => {
    if (path === listPath) return { body: [{ ...challenge, evidenceType: 'PHOTO', completed }] }
    if (path === completionPath && method === 'POST') return upload
    return { body: { session: { id: sessionID, name: 'Sunday Cafe', state: 'OPEN' }, participant: { id: 'participant-1', displayName: 'Alex' }, balance: 0, activeOrderCount: 0, maxUploadBytes: 2_000_000 } }
  }
  page(`/app/challenges/${challengeID}`)
  const button = await screen.findByRole('button', { name: 'Upload photo and complete' })
  expect(screen.getByText('Other participants in this session can view and download this photo.')).toBeInTheDocument()
  expect(screen.getByRole('button', { name: 'Take photo' })).toBeInTheDocument()
  expect(screen.getByRole('button', { name: 'Choose from library' })).toBeInTheDocument()
  await user.click(button)
  expect(screen.getByRole('alert')).toHaveTextContent('Take a photo or choose one')
  const file = new File(['jpeg-content'], 'cat.jpg', { type: 'image/jpeg' })
  await user.upload(screen.getByLabelText('Choose from library input'), file)
  expect(screen.getByRole('img', { name: 'Selected photo preview' })).toHaveAttribute('src', 'blob:photo-preview')
  expect(screen.getByText('cat.jpg')).toBeInTheDocument()
  await user.click(button)
  await waitFor(() => expect(requests.filter((request) => request.path === completionPath)).toHaveLength(1))
  expect(screen.getByRole('button', { name: 'Uploading photo…' })).toBeDisabled()
  await user.click(screen.getByRole('button', { name: 'Uploading photo…' }))
  expect(requests.filter((request) => request.path === completionPath)).toHaveLength(1)
  const post = requests.find((request) => request.path === completionPath)!
  expect(post.body).toBeInstanceOf(FormData)
  const body = post.body as FormData
  expect(JSON.parse(body.get('response') as string)).toEqual({})
  expect(body.get('photo')).toBe(file)
  expect(post.headers.get('Content-Type')).toBeNull()
  expect(post.headers.get('Idempotency-Key')).toMatch(/^photo-[0-9a-f]{32}$/)
  completed = true
  finishUpload({ status: 201, body: { completion: { id: 'completion-1', completedAt: '2026-09-25T00:00:00Z', photoAssetID: 'asset-1' }, ledgerEntry: { id: 'ledger-1', amount: 5 }, balance: 5 } })
  expect(await screen.findByText(/You earned 5 points. Your balance is 5/)).toBeInTheDocument()
  expect(screen.queryByRole('button', { name: 'Upload photo and complete' })).not.toBeInTheDocument()
  await waitFor(() => expect(URL.revokeObjectURL).toHaveBeenCalledWith('blob:photo-preview'))
})

it('requires text with a photo and validates file type and the server configured size', async () => {
  const user = userEvent.setup()
  rememberGuestSession(reference)
  reply = (path, method) => path === listPath ? { body: [{ ...challenge, evidenceType: 'TEXT_AND_PHOTO' }] }
    : path === completionPath && method === 'POST' ? { status: 201, body: { completion: { id: 'completion-1', completedAt: '2026-09-25T00:00:00Z', photoAssetID: 'asset-1' }, ledgerEntry: null, balance: 0 } }
      : { body: { session: { id: sessionID, name: 'Sunday Cafe', state: 'OPEN' }, participant: { id: 'participant-1', displayName: 'Alex' }, balance: 0, activeOrderCount: 0, maxUploadBytes: 1000 } }
  page(`/app/challenges/${challengeID}`)
  const button = await screen.findByRole('button', { name: 'Upload photo and complete' })
  const input = screen.getByLabelText('Choose from library input')
  await user.click(button)
  expect(screen.getByRole('alert')).toHaveTextContent('Add a response')
  await user.type(screen.getByLabelText('Your response'), '  Nice photo  ')
  fireEvent.change(input, { target: { files: [new File(['heic'], 'cat.heic', { type: 'image/heic' })] } })
  await user.click(button)
  expect(screen.getByRole('alert')).toHaveTextContent('HEIC and HEIF are not supported')
  fireEvent.change(input, { target: { files: [new File([new Uint8Array(1001)], 'large.jpg', { type: 'image/jpeg' })] } })
  await user.click(button)
  expect(screen.getByRole('alert')).toHaveTextContent('too large')
  const file = new File(['jpeg'], 'small.jpg', { type: 'image/jpeg' })
  fireEvent.change(input, { target: { files: [file] } })
  await user.click(button)
  const posts = requests.filter((request) => request.path === completionPath)
  expect(posts).toHaveLength(1)
  expect(JSON.parse((posts[0].body as FormData).get('response') as string)).toEqual({ text: 'Nice photo' })
  expect((posts[0].body as FormData).get('photo')).toBe(file)
})

it('retries an uncertain photo submission with the same key and file', async () => {
  const user = userEvent.setup()
  rememberGuestSession(reference)
  let attempts = 0
  reply = (path, method) => {
    if (path === listPath) return { body: [{ ...challenge, evidenceType: 'PHOTO', repeatPolicy: 'REPEATABLE' }] }
    if (path === completionPath && method === 'POST') {
      attempts++
      if (attempts === 1) throw new TypeError('connection dropped')
      return { status: 201, body: { completion: { id: 'completion-1', completedAt: '2026-09-25T00:00:00Z', photoAssetID: 'asset-1' }, ledgerEntry: { id: 'ledger-1', amount: 5 }, balance: 5 } }
    }
    return { body: { session: { id: sessionID, name: 'Sunday Cafe', state: 'OPEN' }, participant: { id: 'participant-1', displayName: 'Alex' }, balance: 0, activeOrderCount: 0, maxUploadBytes: 1000 } }
  }
  page(`/app/challenges/${challengeID}`)
  const button = await screen.findByRole('button', { name: 'Upload photo and complete' })
  const file = new File(['jpeg'], 'cat.jpg', { type: 'image/jpeg' })
  await user.upload(screen.getByLabelText('Choose from library input'), file)
  await user.click(button)
  expect(await screen.findByRole('button', { name: 'Retry same photo' })).toBeInTheDocument()
  expect(screen.getByRole('alert')).toHaveTextContent('upload may have completed')
  expect(screen.getByRole('button', { name: 'Choose from library' })).toBeDisabled()
  await user.click(screen.getByRole('button', { name: 'Retry same photo' }))
  expect(await screen.findByText(/You earned 5 points/)).toBeInTheDocument()
  const posts = requests.filter((request) => request.path === completionPath)
  expect(posts).toHaveLength(2)
  expect(posts[0].headers.get('Idempotency-Key')).toBe(posts[1].headers.get('Idempotency-Key'))
  expect((posts[0].body as FormData).get('photo')).toBe((posts[1].body as FormData).get('photo'))
  await user.keyboard('{Escape}')
  await waitFor(() => expect(screen.queryByRole('dialog')).not.toBeInTheDocument())
  await user.click(screen.getByRole('link', { name: /Say hello/ }))
  expect(await screen.findByRole('button', { name: 'Upload photo and complete' })).toBeInTheDocument()
  expect(screen.queryByRole('dialog')).not.toBeInTheDocument()
  expect(screen.queryByText('cat.jpg')).not.toBeInTheDocument()
})

it.each([
  [400, 'The photo request is invalid'],
  [413, 'Photo exceeds upload limit'],
  [415, 'Photo format is not supported'],
  [422, 'One-shot challenge already completed'],
])('preserves the selected photo after a %i server response', async (status, message) => {
  const user = userEvent.setup()
  rememberGuestSession(reference)
  reply = (path, method) => path === listPath ? { body: [{ ...challenge, evidenceType: 'PHOTO' }] }
    : path === completionPath && method === 'POST' ? { status, body: { error: { message } } }
      : { body: { session: { id: sessionID, name: 'Sunday Cafe', state: 'OPEN' }, participant: { id: 'participant-1', displayName: 'Alex' }, balance: 0, activeOrderCount: 0, maxUploadBytes: 1000 } }
  page(`/app/challenges/${challengeID}`)
  const button = await screen.findByRole('button', { name: 'Upload photo and complete' })
  await user.upload(screen.getByLabelText('Choose from library input'), new File(['jpeg'], 'cat.jpg', { type: 'image/jpeg' }))
  await user.click(button)
  expect(await screen.findByRole('alert')).toHaveTextContent(message)
  expect(screen.getByText('cat.jpg')).toBeInTheDocument()
  expect(screen.getByRole('button', { name: 'Upload photo and complete' })).toBeEnabled()
})

it('uses a fresh key after replacing a photo following a definite error', async () => {
  const user = userEvent.setup()
  rememberGuestSession(reference)
  let posts = 0
  reply = (path, method) => {
    if (path === listPath) return { body: [{ ...challenge, evidenceType: 'PHOTO', repeatPolicy: 'REPEATABLE' }] }
    if (path === completionPath && method === 'POST') {
      posts++
      return posts === 1 ? { status: 415, body: { error: { message: 'Unsupported format' } } }
        : { status: 201, body: { completion: { id: 'completion-1', completedAt: '2026-09-25T00:00:00Z', photoAssetID: 'asset-1' }, ledgerEntry: null, balance: 0 } }
    }
    return { body: { session: { id: sessionID, name: 'Sunday Cafe', state: 'OPEN' }, participant: { id: 'participant-1', displayName: 'Alex' }, balance: 0, activeOrderCount: 0, maxUploadBytes: 1000 } }
  }
  page(`/app/challenges/${challengeID}`)
  const button = await screen.findByRole('button', { name: 'Upload photo and complete' })
  const input = screen.getByLabelText('Choose from library input')
  await user.upload(input, new File(['first'], 'first.jpg', { type: 'image/jpeg' }))
  await user.click(button)
  expect(await screen.findByRole('alert')).toHaveTextContent('Unsupported format')
  fireEvent.change(input, { target: { files: [new File(['second'], 'second.jpg', { type: 'image/jpeg' })] } })
  await user.click(button)
  expect(await screen.findByRole('dialog', { name: 'Challenge complete!' })).toHaveTextContent('You earned 0 points. Your balance is 0.')
  const requestsForCompletion = requests.filter((request) => request.path === completionPath)
  expect(requestsForCompletion).toHaveLength(2)
  expect(requestsForCompletion[0].headers.get('Idempotency-Key')).not.toBe(requestsForCompletion[1].headers.get('Idempotency-Key'))
  expect(URL.revokeObjectURL).toHaveBeenCalledWith('blob:photo-preview')
})

it('shows empty, closed, missing, and API failure states', async () => {
  rememberGuestSession(reference)
  reply = (path) => path === listPath ? { body: [] } : { body: { session: { id: sessionID, name: 'Sunday Cafe', state: 'CLOSED' }, participant: { id: 'participant-1', displayName: 'Alex' }, balance: 0, activeOrderCount: 0 } }
  page()
  expect(await screen.findByRole('heading', { name: 'No challenges yet' })).toBeInTheDocument()
  expect(screen.getByText(/can’t complete them now/)).toBeInTheDocument()
  cleanup()
  reply = (path) => path === listPath ? { body: [challenge] } : { body: { session: { id: sessionID, name: 'Sunday Cafe', state: 'CLOSED' }, participant: { id: 'participant-1', displayName: 'Alex' }, balance: 0, activeOrderCount: 0 } }
  page(`/app/challenges/${challengeID}`)
  expect(await screen.findByText(/Challenges are read-only/)).toBeInTheDocument()
  expect(screen.queryByRole('button', { name: 'Complete challenge' })).not.toBeInTheDocument()
  cleanup()
  page('/app/challenges/missing')
  expect(await screen.findByRole('heading', { name: 'Challenge unavailable' })).toBeInTheDocument()
  cleanup()
  reply = (path) => path === listPath ? { status: 500, body: { error: { message: 'Try later' } } } : { body: { session: { id: sessionID, name: 'Sunday Cafe', state: 'OPEN' }, participant: { id: 'participant-1', displayName: 'Alex' }, balance: 0, activeOrderCount: 0 } }
  page()
  expect(await screen.findByRole('heading', { name: 'We couldn’t load challenges' })).toBeInTheDocument()
  expect(screen.getByText('Try later')).toBeInTheDocument()
  expect(screen.getByRole('button', { name: 'Try again' })).toBeInTheDocument()
})

it('shows past completions after a completed challenge is removed from the active list', async () => {
  const user = userEvent.setup()
  rememberGuestSession(reference)
  reply = (path) => path === listPath ? { body: [] } : path === historyPath ? { body: [{
    id: 'completion-1', challengeID, challengeTitle: 'Say hello', completedAt: '2026-09-25T00:00:00Z', earnedAmount: 5,
  }] } : { body: { session: { id: sessionID, name: 'Sunday Cafe', state: 'CLOSED' }, participant: { id: 'participant-1', displayName: 'Alex' }, balance: 5, activeOrderCount: 0 } }
  page()
  await screen.findByRole('heading', { name: 'No challenges yet' })
  expect(requests.some((request) => request.path === historyPath)).toBe(false)
  await user.click(screen.getByRole('button', { name: 'View past completions' }))
  expect(await screen.findByText('Say hello')).toBeInTheDocument()
  expect(screen.getByText('5 points earned')).toBeInTheDocument()
  expect(screen.queryByRole('button', { name: 'Complete challenge' })).not.toBeInTheDocument()
})

it('shows a protected history photo and keeps the entry if its preview is unavailable', async () => {
  const user = userEvent.setup()
  rememberGuestSession(reference)
  reply = (path) => path === listPath ? { body: [] } : path === historyPath ? { body: [{
    id: 'completion-1', challengeID, challengeTitle: 'Say hello', completedAt: '2026-09-25T00:00:00Z', earnedAmount: 5,
    photoAssetID: '33333333-3333-4333-8333-333333333333',
  }] } : { body: { session: { id: sessionID, name: 'Sunday Cafe', state: 'CLOSED' }, participant: { id: 'participant-1', displayName: 'Alex' }, balance: 5, activeOrderCount: 0, maxUploadBytes: 40_000_000 } }
  page()
  await screen.findByRole('heading', { name: 'No challenges yet' })
  await user.click(screen.getByRole('button', { name: 'View past completions' }))
  const photo = await screen.findByRole('img', { name: 'Photo for Say hello' })
  expect(photo).toHaveAttribute('src', `/api/sessions/${sessionID}/assets/33333333-3333-4333-8333-333333333333/preview`)
  expect(screen.getByRole('link', { name: 'View photo for Say hello' })).toHaveAttribute('href', `/api/sessions/${sessionID}/assets/33333333-3333-4333-8333-333333333333/content`)
  fireEvent.error(photo)
  expect(await screen.findByText('Photo unavailable')).toBeInTheDocument()
  expect(screen.getByText('5 points earned')).toBeInTheDocument()
})

it('turns a stale challenge page read-only when completion discovers the session closed', async () => {
  const user = userEvent.setup()
  rememberGuestSession(reference)
  let state = 'OPEN'
  reply = (path, method) => {
    if (path === listPath) return { body: [challenge] }
    if (path === contextPath) return { body: { session: { id: sessionID, name: 'Sunday Cafe', state }, participant: { id: 'participant-1', displayName: 'Alex' }, balance: 0, activeOrderCount: 0 } }
    if (path === completionPath && method === 'POST') {
      state = 'CLOSED'
      return { status: 409, body: { error: { code: 'CONFLICT', message: 'session is not open' } } }
    }
    return { status: 404, body: { error: { message: 'Not found' } } }
  }
  page(`/app/challenges/${challengeID}`)
  await user.click(await screen.findByRole('button', { name: 'Complete challenge' }))
  expect(await screen.findByText('This cafe is closed. Challenges are read-only.')).toBeInTheDocument()
  expect(screen.queryByRole('button', { name: 'Complete challenge' })).not.toBeInTheDocument()
  expect(requests.filter((request) => request.path === completionPath)).toHaveLength(1)
  expect(requests.filter((request) => request.path === contextPath)).toHaveLength(2)
})

it('sends an expired participant back to the join page and handles missing local session', async () => {
  page()
  expect(await screen.findByRole('heading', { name: 'Open your invitation link' })).toBeInTheDocument()
  expect(requests).toHaveLength(0)
  cleanup()
  rememberGuestSession(reference)
  reply = (path) => path.startsWith('/api/public/')
    ? { body: { id: sessionID, name: 'Sunday Cafe', publicSlug: 'sunday-cafe', state: 'OPEN', description: '' } }
    : { status: 401, body: { error: { message: 'Invalid participant token' } } }
  const { router } = page()
  await waitFor(() => expect(router.state.location.pathname).toBe('/s/sunday-cafe'))
  expect(await screen.findByRole('button', { name: 'Join this cafe' })).toBeInTheDocument()
})
