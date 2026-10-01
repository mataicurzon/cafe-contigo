import { afterEach, beforeEach, expect, it, vi } from 'vitest'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { createMemoryHistory, RouterProvider } from '@tanstack/react-router'
import { cleanup, fireEvent, render, screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { createAppRouter } from './routeTree'
import { rememberGuestSession } from './guestSession'
import { readCart, writeCart } from './guestCart'
import type { MenuItem } from './api'

const sessionID = '11111111-1111-1111-1111-111111111111'
const latteID = '22222222-2222-2222-2222-222222222222'
const teaID = '33333333-3333-3333-3333-333333333333'
const menuPath = `/api/sessions/${sessionID}/menu`
const contextPath = `/api/sessions/${sessionID}/me`
const reference = { sessionID, publicSlug: 'sunday-cafe' }
const latte: MenuItem = {
  id: latteID, name: 'Latte', description: 'Espresso with steamed milk', priceAmount: 6,
  category: 'coffee', sortOrder: 1, isAvailable: true, createdAt: '2026-09-25T00:00:00Z', updatedAt: '2026-09-25T00:00:00Z',
  optionSchema: { milk: ['whole', 'oat'], size: ['small', 'large'] }, photoAssetID: null,
}
const tea: MenuItem = {
  ...latte, id: teaID, name: 'Tea', description: 'Hot tea', priceAmount: 2,
  category: 'tea', sortOrder: 2, optionSchema: {},
}
type Reply = { status?: number; body: unknown }
let requests: string[]
let reply: (path: string) => Reply

function page(path = '/app/menu') {
  const queryClient = new QueryClient({ defaultOptions: { queries: { retry: false } } })
  const router = createAppRouter(createMemoryHistory({ initialEntries: [path] }))
  render(<QueryClientProvider client={queryClient}><RouterProvider router={router} /></QueryClientProvider>)
  return { router, queryClient }
}

function context(state = 'OPEN') {
  return { session: { id: sessionID, name: 'Sunday Cafe', state }, participant: { id: 'participant-1', displayName: 'Alex' }, balance: 12, activeOrderCount: 0 }
}

beforeEach(() => {
  window.localStorage.clear()
  window.sessionStorage.clear()
  Object.defineProperty(window, 'innerWidth', { configurable: true, value: 390 })
  requests = []
  reply = (path) => path === menuPath ? { body: [latte, tea] } : { body: context() }
  vi.stubGlobal('fetch', vi.fn(async (path: string, init?: RequestInit) => {
    requests.push(path)
    expect(init?.credentials).toBe('include')
    expect(init?.method ?? 'GET').toBe('GET')
    const result = reply(path)
    return new Response(JSON.stringify(result.body), { status: result.status ?? 200, headers: { 'Content-Type': 'application/json' } })
  }))
})

afterEach(() => { cleanup(); vi.unstubAllGlobals() })

it('preselects admin defaults from the first choices and carries them into the cart', async () => {
  const user = userEvent.setup()
  rememberGuestSession(reference)
  reply = (path) => path === menuPath ? { body: [{ ...latte, optionSchema: { milk: ['oat', 'whole'], size: ['large', 'small'] } }] } : { body: context() }
  page(`/app/menu/${latteID}`)
  expect(await screen.findByLabelText('milk')).toHaveValue('oat')
  expect(screen.getByLabelText('size')).toHaveValue('large')
  await user.click(screen.getByRole('button', { name: 'Add to cart' }))
  expect(readCart(sessionID).lines[0].customizations).toEqual({ milk: 'oat', size: 'large' })
})

it('shows available items by category and allows valid choices and quantity on a mobile viewport', async () => {
  const user = userEvent.setup()
  rememberGuestSession(reference)
  reply = (path) => path === menuPath ? { body: [latte, tea, { ...tea, id: 'hidden', name: 'Hidden', isAvailable: false }, { ...tea, id: 'coffee-2', name: 'Cortado', category: 'coffee' }] } : { body: context() }
  page()
  const coffee = await screen.findByRole('region', { name: 'coffee' })
  expect(within(coffee).getByRole('link', { name: /Latte/ })).toHaveTextContent('6 credits')
  expect(within(coffee).getByText('Choices: milk: whole, oat · size: small, large')).toBeInTheDocument()
  expect(within(coffee).getByRole('link', { name: /Cortado/ })).toBeInTheDocument()
  expect(within(screen.getByRole('region', { name: 'tea' })).getByRole('link', { name: /Tea/ })).toHaveTextContent('2 credits')
  expect(screen.queryByRole('link', { name: /Hidden/ })).not.toBeInTheDocument()
  await user.click(within(coffee).getByRole('link', { name: /Latte/ }))
  expect(await screen.findByRole('heading', { name: 'Latte' })).toBeInTheDocument()
  expect(screen.getByText('Espresso with steamed milk')).toBeInTheDocument()
  await user.selectOptions(screen.getByLabelText('milk'), 'oat')
  await user.selectOptions(screen.getByLabelText('size'), 'large')
  expect(screen.getByLabelText('milk')).toHaveValue('oat')
  expect(screen.getByLabelText('size')).toHaveValue('large')
  await user.clear(screen.getByLabelText('Quantity'))
  await user.type(screen.getByLabelText('Quantity'), '3')
  expect(screen.getByText('18 credits')).toBeInTheDocument()
  await user.clear(screen.getByLabelText('Quantity'))
  await user.type(screen.getByLabelText('Quantity'), '0')
  expect(screen.getByRole('alert')).toHaveTextContent('whole number greater than zero')
  expect(requests).toContain(menuPath)
})

it('uses protected previews and falls back when a menu image fails to load', async () => {
  rememberGuestSession(reference)
  reply = (path) => path === menuPath ? { body: [{ ...latte, photoAssetID: 'photo-1' }, tea] } : { body: context() }
  page()
  const cardImage = await screen.findByRole('img', { name: 'Latte' })
  expect(cardImage).toHaveAttribute('src', `/api/sessions/${sessionID}/assets/photo-1/preview`)
  fireEvent.error(cardImage)
  expect(await screen.findByRole('img', { name: 'Latte photo unavailable' })).toHaveTextContent('Photo unavailable')
  expect(screen.queryByRole('img', { name: 'Tea' })).not.toBeInTheDocument()
})

it('shows empty and stale item states, removing an item after refetch', async () => {
  rememberGuestSession(reference)
  reply = (path) => path === menuPath ? { body: [] } : { body: context() }
  page()
  expect(await screen.findByRole('heading', { name: 'No items available' })).toBeInTheDocument()
  cleanup()
  page(`/app/menu/${latteID}`)
  expect(await screen.findByRole('heading', { name: 'Item unavailable' })).toBeInTheDocument()
  cleanup()
  let available = true
  reply = (path) => path === menuPath ? { body: available ? [latte] : [] } : { body: context() }
  const { queryClient } = page(`/app/menu/${latteID}`)
  expect(await screen.findByRole('heading', { name: 'Latte' })).toBeInTheDocument()
  available = false
  await queryClient.invalidateQueries({ queryKey: ['participant', 'menu', sessionID] })
  expect(await screen.findByRole('heading', { name: 'Item unavailable' })).toBeInTheDocument()
  expect(screen.queryByLabelText('Quantity')).not.toBeInTheDocument()
})

it('keeps a closed cafe menu readable with selection controls disabled', async () => {
  rememberGuestSession(reference)
  reply = (path) => path === menuPath ? { body: [latte] } : { body: context('CLOSED') }
  page(`/app/menu/${latteID}`)
  expect(await screen.findByRole('heading', { name: 'Latte' })).toBeInTheDocument()
  expect(screen.getByText(/Menu details are read-only/)).toBeInTheDocument()
  expect(screen.getByText(/whole, oat/)).toBeInTheDocument()
  expect(screen.queryByLabelText('Quantity')).not.toBeInTheDocument()
  expect(screen.queryByRole('combobox')).not.toBeInTheDocument()
})

it('shows retryable API errors and sends expired participants to the join page', async () => {
  const user = userEvent.setup()
  rememberGuestSession(reference)
  let failed = true
  reply = (path) => path === menuPath && failed ? { status: 500, body: { error: { message: 'Try later' } } } : path === menuPath ? { body: [tea] } : { body: context() }
  page()
  expect(await screen.findByRole('heading', { name: 'We couldn’t load the menu' })).toBeInTheDocument()
  expect(screen.getByText('Try later')).toBeInTheDocument()
  failed = false
  await user.click(screen.getByRole('button', { name: 'Try again' }))
  expect(await screen.findByRole('link', { name: /Tea/ })).toBeInTheDocument()
  cleanup()
  reply = (path) => path.startsWith('/api/public/')
    ? { body: { id: sessionID, name: 'Sunday Cafe', publicSlug: 'sunday-cafe', state: 'OPEN', description: '' } }
    : path === contextPath ? { body: context() } : { status: 401, body: { error: { message: 'Invalid participant token' } } }
  const { router } = page()
  await waitFor(() => expect(router.state.location.pathname).toBe('/s/sunday-cafe'))
})

it('asks for an invitation when no guest session is saved', async () => {
  page()
  expect(await screen.findByRole('heading', { name: 'Open your invitation link' })).toBeInTheDocument()
  expect(requests).toHaveLength(0)
})

it('confirms each add in a modal and lets the guest continue shopping or checkout without placing an order', async () => {
  const user = userEvent.setup()
  rememberGuestSession(reference)
  const { router } = page(`/app/menu/${latteID}`)
  await user.click(await screen.findByRole('button', { name: 'Add to cart' }))
  let dialog = screen.getByRole('dialog', { name: 'Added to your cart' })
  expect(within(dialog).getByText('1 × Latte is in your cart.')).toBeInTheDocument()
  expect(readCart(sessionID).lines).toHaveLength(1)
  await user.click(within(dialog).getByRole('button', { name: 'Continue adding to your order' }))
  await waitFor(() => expect(router.state.location.pathname).toBe('/app/menu'))
  expect(screen.queryByRole('dialog')).not.toBeInTheDocument()
  await user.click(await screen.findByRole('link', { name: /Tea.*2 credits/ }))
  await user.click(await screen.findByRole('button', { name: 'Add to cart' }))
  dialog = screen.getByRole('dialog', { name: 'Added to your cart' })
  expect(readCart(sessionID).lines).toHaveLength(2)
  await user.click(within(dialog).getByRole('button', { name: 'Checkout' }))
  await waitFor(() => expect(router.state.location.pathname).toBe('/app/checkout'))
  expect(await screen.findByText('Estimated total')).toBeInTheDocument()
  expect(screen.queryByRole('dialog')).not.toBeInTheDocument()
})

it('shows a prominent cart action with the total item quantity and opens checkout', async () => {
  const user = userEvent.setup()
  rememberGuestSession(reference)
  writeCart(sessionID, { lines: [{ menuItemID: latteID, name: 'Latte', quantity: 2, customizations: {} }, { menuItemID: teaID, name: 'Tea', quantity: 1, customizations: {} }], note: '' })
  const { router } = page()
  await user.click(await screen.findByRole('button', { name: 'View cart, 3 items' }))
  await waitFor(() => expect(router.state.location.pathname).toBe('/app/checkout'))
  expect(await screen.findByText('Estimated total')).toBeInTheDocument()
})
