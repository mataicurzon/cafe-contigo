import { useEffect, useState } from 'react'
import { Button, Modal } from '@heroui/react'
import { useQuery } from '@tanstack/react-query'
import { Link, useLocation, useNavigate, useParams } from '@tanstack/react-router'
import { api, errorMessage, isUnauthorized, type MenuItem, type PlaceOrderResult } from './api'
import { GuestShell } from './GuestDashboard'
import { addCartLine, readCart } from './guestCart'
import { readGuestSession } from './guestSession'
import { CelebrationArt } from './CelebrationArt'
import { MenuPhoto } from './MenuPhoto'
import './GuestMenu.css'

declare module '@tanstack/react-router' {
  interface HistoryState {
    orderPlacement?: { sessionID: string; result: PlaceOrderResult }
  }
}

export function GuestMenuPage() {
  const receipt = useLocation({ select: (location) => location.state.orderPlacement })
  const [confirmation, setConfirmation] = useState(() => receipt?.sessionID === readGuestSession()?.sessionID ? receipt?.result : undefined)
  const navigate = useNavigate()

  // Keep the receipt in the modal, then consume it so refresh and back do not replay it.
  useEffect(() => {
    if (receipt) void navigate({ to: '/app/menu', replace: true, state: (state) => ({ ...state, orderPlacement: undefined }) })
  }, [navigate, receipt])

  return <>
    <GuestMenuScreen />
    <Modal.Backdrop isOpen={Boolean(confirmation)} onOpenChange={(open) => { if (!open) setConfirmation(undefined) }} className="challenge-success-backdrop">
      <Modal.Container placement="center" size="sm">
        <Modal.Dialog className="challenge-success-dialog order-success-dialog" aria-describedby="order-success-description">
          <Modal.CloseTrigger aria-label="Close order confirmation" />
          <CelebrationArt />
          <Modal.Header><Modal.Heading>Order placed!</Modal.Heading></Modal.Header>
          <Modal.Body>
            <p className="order-success-number">Order #{confirmation?.order.queuePosition}</p>
            <p id="order-success-description">Your order is in the barista queue.</p>
            <dl className="order-success-summary"><div><dt>Charged total</dt><dd>{credits(confirmation?.order.totalAmount ?? 0)}</dd></div><div><dt>Your balance</dt><dd>{credits(confirmation?.balance ?? 0)}</dd></div></dl>
          </Modal.Body>
          <Modal.Footer><Button autoFocus variant="primary" onPress={() => setConfirmation(undefined)}>Keep browsing</Button><Button variant="secondary" onPress={() => { setConfirmation(undefined); void navigate({ to: '/app/orders' }) }}>View orders</Button></Modal.Footer>
        </Modal.Dialog>
      </Modal.Container>
    </Modal.Backdrop>
  </>
}

export function GuestMenuDetailPage() {
  const { menuItemId } = useParams({ from: '/app/menu/$menuItemId' })
  return <GuestMenuScreen menuItemID={menuItemId} />
}

function credits(amount: number) {
  return `${amount} ${amount === 1 ? 'credit' : 'credits'}`
}

function GuestMenuScreen({ menuItemID }: { menuItemID?: string }) {
  const [session] = useState(readGuestSession)
  const navigate = useNavigate()
  const context = useQuery({
    queryKey: ['participant', 'context', session?.sessionID],
    queryFn: () => api.getParticipantContext(session!.sessionID),
    enabled: Boolean(session), retry: false,
  })
  const menu = useQuery({
    queryKey: ['participant', 'menu', session?.sessionID],
    queryFn: () => api.listParticipantMenu(session!.sessionID),
    enabled: Boolean(session) && context.isSuccess, retry: false,
  })

  useEffect(() => {
    if (session && [context.error, menu.error].some(isUnauthorized)) {
      void navigate({ to: '/s/$publicSlug', params: { publicSlug: session.publicSlug }, replace: true })
    }
  }, [context.error, menu.error, navigate, session])

  if (!session) return <GuestShell><section className="participant-state"><p className="eyebrow">Menu</p><h1>Open your invitation link</h1><p>We couldn’t find a saved cafe on this browser. Open the link from your host to join.</p><Link to="/" className="participant-action">Go to Cafe Contigo</Link></section></GuestShell>
  if (context.isPending) return <GuestShell><section className="participant-state" role="status"><h1>Loading your cafe…</h1></section></GuestShell>
  if (context.isError) return <GuestShell><section className="participant-state"><h1>We couldn’t load your cafe</h1><p>{isUnauthorized(context.error) ? 'Returning to your cafe link…' : errorMessage(context.error)}</p>{!isUnauthorized(context.error) && <Button variant="secondary" onPress={() => void context.refetch()}>Try again</Button>}</section></GuestShell>
  if (menu.isPending) return <GuestShell><section className="participant-state" role="status"><h1>Loading the menu…</h1></section></GuestShell>
  if (menu.isError) return <GuestShell><section className="participant-state"><h1>We couldn’t load the menu</h1><p>{isUnauthorized(menu.error) ? 'Returning to your cafe link…' : errorMessage(menu.error)}</p>{!isUnauthorized(menu.error) && <Button variant="secondary" onPress={() => void menu.refetch()}>Try again</Button>}</section></GuestShell>

  const available = menu.data.filter((item) => item.isAvailable)
  const cartCount = readCart(session.sessionID).lines.reduce((total, line) => total + line.quantity, 0)
  const open = context.data.session.state === 'OPEN'

  if (menuItemID) {
    const item = available.find((entry) => entry.id === menuItemID)
    return <GuestShell>
      <Link to="/app/menu" className="back-link">← All menu items</Link>
      {!item ? <section className="participant-state"><h1>Item unavailable</h1><p>This item is no longer on the menu. See what’s available now.</p><Link to="/app/menu" className="participant-action">All menu items</Link></section> : <MenuItemDetail key={`${item.id}:${item.updatedAt}`} item={item} open={open} sessionID={session.sessionID} />}
    </GuestShell>
  }

  const categories = new Map<string, MenuItem[]>()
  for (const item of available) {
    const group = categories.get(item.category) ?? []
    group.push(item)
    categories.set(item.category, group)
  }

  return <GuestShell>
    <div className="guest-menu-heading"><div><h1>Menu</h1><p>Go make money to order this.</p></div><Button variant="primary" className="guest-cart-button" aria-label={`View cart, ${cartCount} ${cartCount === 1 ? 'item' : 'items'}`} onPress={() => void navigate({ to: '/app/checkout' })}><svg viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="1.8" strokeLinecap="round" strokeLinejoin="round" aria-hidden="true"><path d="M3 3h2l3 12h11l2-9H6" /><circle cx="9" cy="20" r="1" /><circle cx="18" cy="20" r="1" /></svg><span>View cart</span><span className="guest-cart-count" aria-hidden="true">{cartCount}</span></Button></div>
    {!open && <p className="guest-menu-note">This cafe is closed. You can view the menu, but can’t order now.</p>}
    {available.length === 0 ? <section className="participant-state"><h2>No items available</h2><p>Your host hasn’t added any available menu items yet.</p></section> : <div className="guest-menu-groups">{Array.from(categories, ([category, items]) => <section key={category} aria-label={category} className="guest-menu-group">
      <h2>{category}</h2>
      <div className="guest-menu-list">{items.map((item) => <Link key={item.id} to="/app/menu/$menuItemId" params={{ menuItemId: item.id }} className="guest-menu-card">
        {item.photoAssetID && <MenuPhoto key={item.photoAssetID} className="guest-menu-card-photo" alt={item.name} src={`/api/sessions/${encodeURIComponent(session.sessionID)}/assets/${encodeURIComponent(item.photoAssetID)}/preview`} />}
        <span className="guest-menu-card-copy"><strong>{item.name}</strong>{item.description && <small>{item.description}</small>}{Object.entries(item.optionSchema).length > 0 && <small>Choices: {Object.entries(item.optionSchema).map(([name, values]) => `${name}: ${values.join(', ') || 'none'}`).join(' · ')}</small>}</span>
        <span className="guest-menu-card-price">{credits(item.priceAmount)}</span><span aria-hidden="true">→</span>
      </Link>)}</div>
    </section>)}</div>}
  </GuestShell>
}

function MenuItemDetail({ item, open, sessionID }: { item: MenuItem; open: boolean; sessionID: string }) {
  const navigate = useNavigate()
  const options = Object.entries(item.optionSchema)
  const [choices, setChoices] = useState<Record<string, string>>(() => Object.fromEntries(options.filter(([, values]) => values.length > 0).map(([name, values]) => [name, values[0]])))
  const [quantity, setQuantity] = useState('1')
  const [added, setAdded] = useState(false)
  const count = Number(quantity)
  const validQuantity = /^[1-9]\d*$/.test(quantity) && Number.isSafeInteger(count) && count <= 2147483647 && Number.isSafeInteger(item.priceAmount * count)

  return <section className="guest-menu-detail">
    <p className="eyebrow">{item.category}</p><h1>{item.name}</h1>
    {item.photoAssetID && <MenuPhoto key={item.photoAssetID} className="guest-menu-detail-photo" alt={item.name} src={`/api/sessions/${encodeURIComponent(sessionID)}/assets/${encodeURIComponent(item.photoAssetID)}/preview`} />}
    {item.description && <p className="guest-menu-description">{item.description}</p>}
    <p className="guest-menu-unit-price">{credits(item.priceAmount)} each</p>
    {!open && <p className="guest-menu-note">This cafe is closed. Menu details are read-only.</p>}
    {options.length > 0 && <div className="guest-menu-options"><h2>Available choices</h2>{options.map(([name, values]) => <div key={name} className="guest-menu-option">
      {open && values.length > 0 ? <label className="field"><span>{name}</span><select value={choices[name]} onChange={(event) => setChoices({ ...choices, [name]: event.target.value })}>{values.map((value) => <option key={value} value={value}>{value}</option>)}</select></label> : <p><strong>{name}</strong>: {values.length > 0 ? values.join(', ') : 'No choices available'}</p>}
    </div>)}</div>}
    {open && <div className="guest-menu-quantity"><label className="field"><span>Quantity</span><input type="number" min="1" step="1" inputMode="numeric" value={quantity} onChange={(event) => setQuantity(event.target.value)} aria-invalid={!validQuantity} /></label>
      {!validQuantity && <p role="alert">Enter a whole number greater than zero.</p>}
      <div className="guest-menu-total"><span>Estimated selection total</span><strong>{validQuantity ? credits(item.priceAmount * count) : '—'}</strong></div>
      <div className="guest-menu-actions"><Button isDisabled={!validQuantity} onPress={() => { addCartLine(sessionID, { menuItemID: item.id, name: item.name, quantity: count, customizations: choices }); setAdded(true) }}>Add to cart</Button></div>
    </div>}
    <Modal.Backdrop isOpen={added} onOpenChange={setAdded} variant="blur">
      <Modal.Container placement="center" size="sm">
        <Modal.Dialog className="cart-confirmation-dialog" aria-describedby="cart-confirmation-description">
          <Modal.CloseTrigger aria-label="Close cart confirmation" />
          <Modal.Header><span className="cart-confirmation-check" aria-hidden="true">✓</span><Modal.Heading>Added to your cart</Modal.Heading></Modal.Header>
          <Modal.Body><p id="cart-confirmation-description">{count} × {item.name} is in your cart.</p>{Object.keys(choices).length > 0 && <p className="cart-confirmation-choices">{Object.entries(choices).map(([name, value]) => `${name}: ${value}`).join(' · ')}</p>}<p className="cart-confirmation-help">Ready to order, or would you like something else?</p></Modal.Body>
          <Modal.Footer><Button variant="primary" onPress={() => { setAdded(false); void navigate({ to: '/app/checkout' }) }}>Checkout</Button><Button variant="secondary" onPress={() => { setAdded(false); void navigate({ to: '/app/menu' }) }}>Continue adding to your order</Button></Modal.Footer>
        </Modal.Dialog>
      </Modal.Container>
    </Modal.Backdrop>
  </section>
}
