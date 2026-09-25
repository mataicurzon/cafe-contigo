import { useEffect, useRef, useState, type FormEvent } from 'react'
import { Button } from '@heroui/react'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { Link, useNavigate } from '@tanstack/react-router'
import { api, ApiError, errorMessage, isUnauthorized, type MenuItem, type ParticipantContext, type PlaceOrderResult } from './api'
import { GuestShell } from './GuestDashboard'
import { readCart, writeCart, type Cart } from './guestCart'
import { readGuestSession } from './guestSession'
import './GuestOrders.css'

const credits = (amount: number) => `${amount} ${amount === 1 ? 'credit' : 'credits'}`

function checkoutError(error: unknown) {
  if (error instanceof ApiError) {
    if (error.code === 'INSUFFICIENT_BALANCE') return 'Your balance is too low for the current prices. Earn more credits or reduce your cart.'
    if (error.code === 'NOT_FOUND' || /unavailable/i.test(error.message)) return 'An item is no longer available. Review your cart and remove or replace it.'
    if (/session is not open/i.test(error.message)) return 'This cafe is closed. Your cart is saved for review.'
    if (error.status === 400) return `Please review your item choices and quantities. ${error.message}`
  }
  return `${errorMessage(error)} Your cart is saved. Try again when ready.`
}

function lineProblem(line: Cart['lines'][number], item: MenuItem | undefined) {
  if (!item) return 'This item is no longer available.'
  if (!Number.isInteger(line.quantity) || line.quantity < 1 || line.quantity > 2147483647) return 'Enter a quantity from 1 to 2147483647.'
  if (!Number.isSafeInteger(line.quantity * item.priceAmount)) return 'This quantity is too large.'
  for (const [name, value] of Object.entries(line.customizations)) {
    if (!item.optionSchema[name]?.includes(value)) return `The ${name} choice is no longer available. Remove this item and add it again.`
  }
  return ''
}

export function GuestCheckoutPage() {
  const [session] = useState(readGuestSession)
  const [cart, setCart] = useState<Cart>(() => session ? readCart(session.sessionID) : { lines: [], note: '' })
  const [confirmation, setConfirmation] = useState<PlaceOrderResult | null>(null)
  const submitting = useRef(false)
  const queryClient = useQueryClient()
  const navigate = useNavigate()
  const contextKey = ['participant', 'context', session?.sessionID]
  const menuKey = ['participant', 'menu', session?.sessionID]
  const ordersKey = ['participant', 'orders', session?.sessionID]
  const context = useQuery({ queryKey: contextKey, queryFn: () => api.getParticipantContext(session!.sessionID), enabled: Boolean(session), retry: false })
  const menu = useQuery({ queryKey: menuKey, queryFn: () => api.listParticipantMenu(session!.sessionID), enabled: Boolean(session) && context.isSuccess, retry: false })
  const place = useMutation({
    mutationFn: (current: Cart) => api.placeOrder(session!.sessionID, current.lines.map(({ menuItemID, quantity, customizations }) => ({ menuItemID, quantity, customizations })), current.note.trim()),
    onSuccess: (result) => {
      writeCart(session!.sessionID, { lines: [], note: '' })
      setCart({ lines: [], note: '' })
      setConfirmation(result)
      queryClient.setQueryData<ParticipantContext>(contextKey, (previous) => previous && { ...previous, balance: result.balance, activeOrderCount: previous.activeOrderCount + 1 })
      void queryClient.invalidateQueries({ queryKey: contextKey })
      void queryClient.invalidateQueries({ queryKey: menuKey })
      void queryClient.invalidateQueries({ queryKey: ordersKey })
    },
    onError: () => {
      void queryClient.invalidateQueries({ queryKey: contextKey })
      void queryClient.invalidateQueries({ queryKey: menuKey })
    },
    onSettled: () => { submitting.current = false },
  })

  useEffect(() => {
    if (session && [context.error, menu.error, place.error].some(isUnauthorized)) {
      void navigate({ to: '/s/$publicSlug', params: { publicSlug: session.publicSlug }, replace: true })
    }
  }, [context.error, menu.error, navigate, place.error, session])

  function updateCart(next: Cart) {
    if (submitting.current) return
    setCart(next)
    if (session) writeCart(session.sessionID, next)
    place.reset()
  }

  function submit(event: FormEvent<HTMLFormElement>) {
    event.preventDefault()
    if (submitting.current || place.isPending || confirmation || !session || !context.data || !menu.data || context.data.session.state !== 'OPEN' || cart.lines.length === 0) return
    const items = new Map(menu.data.map((item) => [item.id, item]))
    if (cart.lines.some((line) => lineProblem(line, items.get(line.menuItemID)))) return
    const estimate = cart.lines.reduce((total, line) => total + items.get(line.menuItemID)!.priceAmount * line.quantity, 0)
    if (!Number.isSafeInteger(estimate) || estimate > context.data.balance) return
    submitting.current = true
    place.mutate(cart)
  }

  if (!session) return <GuestShell><section className="participant-state"><h1>Open your invitation link</h1><p>We couldn’t find a saved cafe on this browser. Open the link from your host to join.</p><Link to="/" className="participant-action">Go to Cafe Contigo</Link></section></GuestShell>
  if (confirmation) return <GuestShell><section className="participant-state guest-order-confirmation" role="status"><p className="eyebrow">Order placed</p><h1>Your order is PLACED</h1><p>Queue position {confirmation.order.queuePosition}</p><p>Charged total: <strong>{credits(confirmation.order.totalAmount)}</strong></p><p>Updated balance: <strong>{credits(confirmation.balance)}</strong></p><Link to="/app/orders" className="participant-action">See your orders</Link><Link to="/app/menu" className="back-link">Order another item</Link></section></GuestShell>
  if (context.isPending) return <GuestShell><section className="participant-state" role="status"><h1>Loading checkout…</h1></section></GuestShell>
  if (context.isError) return <GuestShell><section className="participant-state"><h1>We couldn’t load checkout</h1><p>{errorMessage(context.error)}</p><Button onPress={() => void context.refetch()}>Try again</Button></section></GuestShell>
  if (menu.isPending) return <GuestShell><section className="participant-state" role="status"><h1>Loading checkout…</h1></section></GuestShell>
  if (menu.isError) return <GuestShell><section className="participant-state"><h1>We couldn’t load checkout</h1><p>{errorMessage(menu.error)}</p><Button onPress={() => void menu.refetch()}>Try again</Button></section></GuestShell>

  const items = new Map(menu.data.map((item) => [item.id, item]))
  const problems = cart.lines.map((line) => lineProblem(line, items.get(line.menuItemID)))
  const estimate = cart.lines.reduce((total, line) => total + (items.get(line.menuItemID)?.priceAmount ?? 0) * line.quantity, 0)
  const insufficient = Number.isSafeInteger(estimate) && estimate > context.data.balance
  const canSubmit = context.data.session.state === 'OPEN' && cart.lines.length > 0 && problems.every((problem) => !problem) && Number.isSafeInteger(estimate) && !insufficient && !place.isPending

  return <GuestShell>
    <Link to="/app/menu" className="back-link">← Keep browsing</Link>
    <div className="guest-orders-heading"><p className="eyebrow">Your cafe</p><h1>Checkout</h1><p>Review your choices before placing your order.</p></div>
    {cart.lines.length === 0 ? <section className="participant-state"><h2>Your cart is empty</h2><p>Choose something from the menu to get started.</p><Link to="/app/menu" className="participant-action">Browse menu</Link></section> : <form className="guest-checkout" onSubmit={submit}>
      <div className="guest-order-list">{cart.lines.map((line, index) => {
        const item = items.get(line.menuItemID)
        return <section className="guest-order-card" key={`${line.menuItemID}:${index}`} aria-label={`${line.name} in cart`}>
          <div className="guest-order-card-heading"><h2>{item?.name ?? line.name}</h2><Button variant="tertiary" size="sm" isDisabled={place.isPending} onPress={() => updateCart({ ...cart, lines: cart.lines.filter((_, at) => at !== index) })}>Remove</Button></div>
          {item && <p>{credits(item.priceAmount)} each</p>}
          {item && Object.entries(item.optionSchema).filter(([, values]) => values.length > 0).map(([name, values]) => <label className="field" key={name}><span>{name} for {line.name}</span><select disabled={place.isPending} value={line.customizations[name] ?? ''} onChange={(event) => updateCart({ ...cart, lines: cart.lines.map((current, at) => at === index ? { ...current, customizations: { ...current.customizations, [name]: event.target.value } } : current) })}><option value="">No selection</option>{values.map((value) => <option key={value} value={value}>{value}</option>)}</select></label>)}
          <label className="field guest-cart-quantity"><span>Quantity for {line.name}</span><input disabled={place.isPending} type="number" min="1" max="2147483647" step="1" inputMode="numeric" value={line.quantity} onChange={(event) => updateCart({ ...cart, lines: cart.lines.map((current, at) => at === index ? { ...current, quantity: Number(event.target.value) } : current) })} /></label>
          {problems[index] && <p className="form-notice" role="alert">{problems[index]}</p>}
        </section>
      })}</div>
      <label className="field"><span>Order note (optional)</span><textarea disabled={place.isPending} value={cart.note} onChange={(event) => updateCart({ ...cart, note: event.target.value })} placeholder="Anything your host should know?" /></label>
      <div className="guest-checkout-summary"><span>Estimated total</span><strong>{Number.isSafeInteger(estimate) ? credits(estimate) : '—'}</strong><span>Your balance</span><strong>{credits(context.data.balance)}</strong></div>
      <p className="guest-checkout-hint">The cafe confirms the final price when you place your order.</p>
      {context.data.session.state !== 'OPEN' && <p className="form-notice" role="alert">This cafe is closed. Ordering is unavailable.</p>}
      {insufficient && <p className="form-notice" role="alert">You need {credits(estimate - context.data.balance)} more. <Link to="/app/challenges">Earn credits</Link> or reduce your cart.</p>}
      {place.isError && <p className="form-notice" role="alert">{checkoutError(place.error)} {place.error instanceof ApiError && place.error.code === 'INSUFFICIENT_BALANCE' && <Link to="/app/challenges">Earn credits</Link>}</p>}
      <Button type="submit" variant="primary" isDisabled={!canSubmit}>{place.isPending ? 'Placing order…' : 'Place order'}</Button>
    </form>}
  </GuestShell>
}
