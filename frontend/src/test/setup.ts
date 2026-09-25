import '@testing-library/jest-dom/vitest'
import { vi } from 'vitest'

vi.stubGlobal('scrollTo', vi.fn())
window.scrollTo = vi.fn()
