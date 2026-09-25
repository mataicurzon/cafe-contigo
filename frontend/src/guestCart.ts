import type { OrderSelection } from './api'

export type CartLine = OrderSelection & { name: string }
export type Cart = { lines: CartLine[]; note: string }

const emptyCart = (): Cart => ({ lines: [], note: '' })
const key = (sessionID: string) => `cafe_contigo_cart:${sessionID}`

export function readCart(sessionID: string): Cart {
  try {
    const saved: unknown = JSON.parse(window.sessionStorage.getItem(key(sessionID)) || 'null')
    if (!saved || typeof saved !== 'object' || !('lines' in saved) || !Array.isArray(saved.lines)) return emptyCart()
    const lines = saved.lines.filter((line: unknown): line is CartLine => {
      if (!line || typeof line !== 'object') return false
      const value = line as Partial<CartLine>
      return typeof value.menuItemID === 'string' && typeof value.name === 'string'
        && Number.isInteger(value.quantity) && value.quantity! > 0
        && Boolean(value.customizations) && typeof value.customizations === 'object' && !Array.isArray(value.customizations)
    })
    return { lines, note: 'note' in saved && typeof saved.note === 'string' ? saved.note : '' }
  } catch { return emptyCart() }
}

export function writeCart(sessionID: string, cart: Cart) {
  try { window.sessionStorage.setItem(key(sessionID), JSON.stringify(cart)) } catch { /* Storage may be disabled. */ }
}

export function addCartLine(sessionID: string, line: CartLine) {
  const cart = readCart(sessionID)
  const same = cart.lines.find((current) => current.menuItemID === line.menuItemID
    && JSON.stringify(current.customizations) === JSON.stringify(line.customizations))
  if (same && Number.isSafeInteger(same.quantity + line.quantity)) same.quantity += line.quantity
  else cart.lines.push(line)
  writeCart(sessionID, cart)
}
