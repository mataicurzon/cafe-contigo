import { afterEach, beforeEach, expect, it, vi } from 'vitest'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { createMemoryHistory, RouterProvider } from '@tanstack/react-router'
import { cleanup, fireEvent, render, screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { createAppRouter } from './routeTree'
import { rememberGuestSession } from './guestSession'
import type { SessionPhoto, SessionPhotoPage } from './api'

const sessionID = '11111111-1111-4111-8111-111111111111'
const first: SessionPhoto = { assetID: 'photo-1', completionID: 'completion-1', challengeID: 'challenge-1', challengeTitle: 'Find the cat', uploadedBy: 'Alex', createdAt: '2026-09-30T01:00:00Z', previewURL: `/api/sessions/${sessionID}/assets/photo-1/preview`, contentURL: `/api/sessions/${sessionID}/assets/photo-1/content` }
const second: SessionPhoto = { ...first, assetID: 'photo-2', completionID: 'completion-2', challengeTitle: 'Coffee art', uploadedBy: 'Bea', previewURL: `/api/sessions/${sessionID}/assets/photo-2/preview`, contentURL: `/api/sessions/${sessionID}/assets/photo-2/content` }
const hidden: SessionPhoto = { ...first, assetID: 'photo-hidden', challengeTitle: 'Quiet corner', hidden: true }
let firstPage: SessionPhotoPage
let secondPage: SessionPhotoPage
let errorPath = ''
let posts: Array<{ path: string; body: unknown }>
let reads: string[]

function page(path: string) {
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } })
  const router = createAppRouter(createMemoryHistory({ initialEntries: [path] }))
  render(<QueryClientProvider client={client}><RouterProvider router={router} /></QueryClientProvider>)
  return router
}

beforeEach(() => {
  window.localStorage.clear()
  firstPage = { items: [first, second], nextCursor: 'page-two' }
  secondPage = { items: [hidden], nextCursor: null }
  errorPath = ''
  posts = []
  reads = []
  vi.stubGlobal('fetch', vi.fn(async (path: string, init?: RequestInit) => {
    reads.push(path)
    expect(init?.credentials).toBe('include')
    if (path === errorPath) return new Response(JSON.stringify({ error: { message: 'Unavailable' } }), { status: 503, headers: { 'Content-Type': 'application/json' } })
    if (path.endsWith('/photos/downloads')) {
      posts.push({ path, body: JSON.parse(String(init?.body)) })
      return new Response(new Blob(['zip'], { type: 'application/zip' }), { headers: { 'Content-Type': 'application/zip' } })
    }
    const body = path.includes('/orders/mine') ? [] : path.endsWith('/me') ? { session: { id: sessionID, name: 'Sunday Cafe', state: 'CLOSED' }, participant: { id: 'participant-1', displayName: 'Alex' }, balance: 0, activeOrderCount: 0 }
      : path.endsWith(`/admin/sessions/${sessionID}`) ? { id: sessionID, name: 'Sunday Cafe', state: 'CLOSED' }
        : path.includes('cursor=page-two') ? secondPage : path.includes('/photos?') ? firstPage : {}
    return new Response(JSON.stringify(body), { headers: { 'Content-Type': 'application/json' } })
  }))
  vi.stubGlobal('URL', class extends URL { static createObjectURL = vi.fn(() => 'blob:archive'); static revokeObjectURL = vi.fn() })
  vi.spyOn(HTMLAnchorElement.prototype, 'click').mockImplementation(() => {})
})

afterEach(() => { cleanup(); vi.unstubAllGlobals(); vi.restoreAllMocks() })

it.each([375, 1280])('shows a closed guest gallery at %ipx and keeps hidden photos out of its feed', async (width) => {
  window.innerWidth = width
  rememberGuestSession({ sessionID, publicSlug: 'sunday-cafe' })
  secondPage = { items: [], nextCursor: null }
  const router = page('/app/dashboard')
  const navigation = await screen.findByRole('navigation', { name: 'Guest navigation' })
  await userEvent.click(within(navigation).getByRole('link', { name: 'Photos' }))
  expect(await screen.findByRole('heading', { name: 'Challenge photos' })).toBeInTheDocument()
  expect(router.state.location.pathname).toBe('/app/photos')
  expect(screen.getByText(/This session is closed/)).toBeInTheDocument()
  expect(screen.getByRole('img', { name: 'Find the cat by Alex' })).toHaveAttribute('src', first.previewURL)
  expect(reads).toContain(`/api/sessions/${sessionID}/photos?limit=24`)
  expect(reads).not.toContain(`/api/admin/sessions/${sessionID}/photos?limit=24`)
  expect(screen.queryByText('Quiet corner')).not.toBeInTheDocument()
  await userEvent.click(screen.getByRole('button', { name: 'Next page' }))
  expect(await screen.findByText('Page 2')).toBeInTheDocument()
  expect(screen.queryByText('Quiet corner')).not.toBeInTheDocument()
})

it('keeps selected IDs across admin pages and sends the selected archive request', async () => {
  const createObjectURL = vi.spyOn(URL, 'createObjectURL')
  page(`/admin/sessions/${sessionID}/photos`)
  expect(await screen.findByText('Coffee art')).toBeInTheDocument()
  fireEvent.click(screen.getByRole('checkbox', { name: 'Select Find the cat by Alex' }))
  expect(screen.getByText('1 photo selected')).toBeInTheDocument()
  expect(screen.getByRole('checkbox', { name: 'Select Find the cat by Alex' })).toBeChecked()
  expect(screen.getByRole('link', { name: 'Download original' })).toHaveAttribute('href', `${first.contentURL}?download=1`)
  await userEvent.click(screen.getByRole('button', { name: 'Next page' }))
  expect(await screen.findByText('Quiet corner')).toBeInTheDocument()
  expect(screen.getByText('Hidden from guests')).toBeInTheDocument()
  await userEvent.click(screen.getByRole('button', { name: 'Select this page' }))
  expect(screen.getByText('2 photos selected')).toBeInTheDocument()
  expect(screen.getByRole('checkbox', { name: 'Select Quiet corner by Alex' })).toBeChecked()
  await userEvent.click(screen.getByRole('button', { name: 'Download photos' }))
  await waitFor(() => expect(posts).toEqual([{ path: `/api/admin/sessions/${sessionID}/photos/downloads`, body: { assetIDs: ['photo-1', 'photo-hidden'] } }]))
  expect(createObjectURL).toHaveBeenCalledOnce()
})

it('uses server-side all selection without paging through every photo and opens detail with a preview', async () => {
  page(`/admin/sessions/${sessionID}/photos`)
  await screen.findByText('Coffee art')
  await userEvent.click(screen.getByRole('button', { name: 'Select all session photos' }))
  expect(screen.getByText(/All session photos selected/)).toBeInTheDocument()
  expect(screen.getByRole('checkbox', { name: 'Select Find the cat by Alex' })).toBeDisabled()
  await userEvent.click(screen.getByRole('button', { name: 'Download photos' }))
  await waitFor(() => expect(posts).toEqual([{ path: `/api/admin/sessions/${sessionID}/photos/downloads`, body: { all: true } }]))
  expect(reads.some((path) => path.includes('cursor='))).toBe(false)
  await userEvent.click(screen.getAllByRole('button', { name: 'View' })[0])
  const dialog = screen.getByRole('dialog')
  expect(within(dialog).getByRole('img', { name: 'Find the cat by Alex' })).toHaveAttribute('src', first.previewURL)
  expect(within(dialog).getByRole('link', { name: 'Download original' })).toHaveAttribute('href', `${first.contentURL}?download=1`)
  fireEvent.keyDown(document, { key: 'Escape' })
  expect(screen.queryByRole('dialog')).not.toBeInTheDocument()
})

it('selects a visible range and sends only guest-authorized IDs', async () => {
  rememberGuestSession({ sessionID, publicSlug: 'sunday-cafe' })
  page('/app/photos')
  await screen.findByText('Coffee art')
  fireEvent.click(screen.getByRole('checkbox', { name: 'Select Find the cat by Alex' }))
  fireEvent.click(screen.getByRole('checkbox', { name: 'Select Coffee art by Bea' }), { shiftKey: true })
  expect(screen.getByText('2 photos selected')).toBeInTheDocument()
  await userEvent.click(screen.getByRole('button', { name: 'Download photos' }))
  await waitFor(() => expect(posts).toEqual([{ path: `/api/sessions/${sessionID}/photos/downloads`, body: { assetIDs: ['photo-1', 'photo-2'] } }]))
})

it('shows empty, feed failure, and preview failure with recovery actions', async () => {
  rememberGuestSession({ sessionID, publicSlug: 'sunday-cafe' })
  firstPage = { items: [], nextCursor: null }
  const router = page('/app/photos')
  expect(await screen.findByText('No challenge photos yet')).toBeInTheDocument()
  cleanup()
  firstPage = { items: [first], nextCursor: null }
  errorPath = `/api/sessions/${sessionID}/photos?limit=24`
  page('/app/photos')
  expect(await screen.findByRole('alert')).toHaveTextContent('Unavailable')
  errorPath = ''
  await userEvent.click(screen.getByRole('button', { name: 'Try again' }))
  const preview = await screen.findByRole('img', { name: 'Find the cat by Alex' })
  fireEvent.error(preview)
  expect(screen.getByText('Preview unavailable')).toBeInTheDocument()
  await userEvent.click(screen.getByRole('button', { name: 'Retry preview' }))
  expect(screen.getByRole('img', { name: 'Find the cat by Alex' })).toBeInTheDocument()
  expect(router.state.location.pathname).toBe('/app/photos')
})

it('reports a failed archive request without claiming a download succeeded', async () => {
  rememberGuestSession({ sessionID, publicSlug: 'sunday-cafe' })
  errorPath = `/api/sessions/${sessionID}/photos/downloads`
  page('/app/photos')
  await screen.findByText('Coffee art')
  await userEvent.click(screen.getByRole('button', { name: 'Select this page' }))
  await userEvent.click(screen.getByRole('button', { name: 'Download photos' }))
  expect(await screen.findByRole('alert')).toHaveTextContent('Download failed: Unavailable')
  expect(URL.createObjectURL).not.toHaveBeenCalled()
})
