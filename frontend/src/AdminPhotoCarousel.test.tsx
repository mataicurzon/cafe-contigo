import { afterEach, beforeEach, expect, it, vi } from 'vitest'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { act, cleanup, fireEvent, render, screen, waitFor } from '@testing-library/react'
import { AdminPhotoCarousel } from './AdminPhotoCarousel'
import type { SessionPhoto, SessionPhotoPage } from './api'

const sessionID = '11111111-1111-4111-8111-111111111111'
const path = `/api/admin/sessions/${sessionID}/photos?limit=12&visible=1`
const first: SessionPhoto = {
  assetID: 'photo-1', completionID: 'completion-1', challengeID: 'challenge-1',
  challengeTitle: 'Find the cat', uploadedBy: 'Alex', createdAt: '2026-09-30T01:00:00Z',
  previewURL: `/api/admin/sessions/${sessionID}/assets/photo-1/preview`,
  contentURL: `/api/admin/sessions/${sessionID}/assets/photo-1/content`, hidden: false,
}
const second: SessionPhoto = { ...first, assetID: 'photo-2', completionID: 'completion-2', challengeTitle: 'Coffee art', uploadedBy: 'Bea', previewURL: `/api/admin/sessions/${sessionID}/assets/photo-2/preview` }
let page: SessionPhotoPage
let fail = false
let reads: string[]

function renderCarousel(state: 'OPEN' | 'CLOSED' = 'OPEN') {
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } })
  render(<QueryClientProvider client={client}><AdminPhotoCarousel sessionID={sessionID} sessionState={state} /></QueryClientProvider>)
}

beforeEach(() => {
  page = { items: [], nextCursor: null }
  fail = false
  reads = []
  vi.stubGlobal('fetch', vi.fn(async (url: string, init?: RequestInit) => {
    reads.push(url)
    expect(init?.credentials).toBe('include')
    return new Response(JSON.stringify(fail ? { error: { message: 'Feed unavailable' } } : page), {
      status: fail ? 503 : 200, headers: { 'Content-Type': 'application/json' },
    })
  }))
})

afterEach(() => { cleanup(); vi.useRealTimers(); vi.unstubAllGlobals(); vi.restoreAllMocks() })

it('shows empty and closed states, then new eligible photos appear on the next visible poll', async () => {
  const visibility = vi.spyOn(document, 'visibilityState', 'get').mockReturnValue('visible')
  vi.useFakeTimers({ toFake: ['setInterval', 'clearInterval'] })
  renderCarousel('CLOSED')
  expect(await screen.findByText('No shared challenge photos yet.')).toBeInTheDocument()
  expect(screen.getByText(/This session is closed/)).toBeInTheDocument()
  expect(reads).toEqual([path])
  page = { items: [first], nextCursor: null }
  await act(async () => { await vi.advanceTimersByTimeAsync(5000) })
  expect(await screen.findByRole('img', { name: 'Find the cat by Alex' })).toHaveAttribute('src', first.previewURL)
  expect(reads).toHaveLength(2)
  visibility.mockReturnValue('hidden')
  fireEvent(document, new Event('visibilitychange'))
  page = { items: [second], nextCursor: null }
  await act(async () => { await vi.advanceTimersByTimeAsync(10000) })
  expect(reads).toHaveLength(2)
  visibility.mockReturnValue('visible')
  fireEvent(document, new Event('visibilitychange'))
  expect(await screen.findByRole('img', { name: 'Coffee art by Bea' })).toBeInTheDocument()
})

it('navigates a bounded page and handles a broken preview and hidden/deleted removals', async () => {
  page = { items: [second, first], nextCursor: 'next-page' }
  renderCarousel()
  const image = await screen.findByRole('img', { name: 'Coffee art by Bea' })
  expect(image).toHaveAttribute('src', second.previewURL)
  fireEvent.error(image)
  expect(screen.getByRole('img', { name: 'Coffee art photo unavailable' })).toHaveTextContent('Photo unavailable')
  fireEvent.click(screen.getByRole('button', { name: 'Retry image' }))
  expect(screen.getByRole('img', { name: 'Coffee art by Bea' })).toBeInTheDocument()
  fireEvent.click(screen.getByRole('button', { name: 'Next photo' }))
  expect(screen.getByRole('img', { name: 'Find the cat by Alex' })).toBeInTheDocument()
  page = { items: [first], nextCursor: null } // second was hidden or deleted
  fireEvent.click(screen.getByRole('button', { name: 'Refresh' }))
  await waitFor(() => expect(screen.queryByText('Coffee art')).not.toBeInTheDocument())
  expect(screen.getByRole('img', { name: 'Find the cat by Alex' })).toBeInTheDocument()
})

it('rotates photos even when a five-second poll returns the same page', async () => {
  vi.spyOn(document, 'visibilityState', 'get').mockReturnValue('visible')
  vi.useFakeTimers({ toFake: ['setInterval', 'clearInterval'] })
  page = { items: [second, first], nextCursor: null }
  renderCarousel()
  expect(await screen.findByRole('img', { name: 'Coffee art by Bea' })).toBeInTheDocument()
  await act(async () => { await vi.advanceTimersByTimeAsync(7000) })
  expect(screen.getByRole('img', { name: 'Find the cat by Alex' })).toBeInTheDocument()
  expect(reads).toHaveLength(2)
})

it('keeps the last page visible after a refresh failure', async () => {
  page = { items: [first], nextCursor: null }
  renderCarousel()
  expect(await screen.findByRole('img', { name: 'Find the cat by Alex' })).toBeInTheDocument()
  fail = true
  fireEvent.click(screen.getByRole('button', { name: 'Refresh' }))
  expect(await screen.findByRole('alert')).toHaveTextContent('Feed unavailable')
  expect(screen.getByRole('img', { name: 'Find the cat by Alex' })).toBeInTheDocument()
})
