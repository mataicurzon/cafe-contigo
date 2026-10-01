import { expect, it } from 'vitest'
import { customizationSchema, customizationsFromSchema } from './customizationForm'

it.each([
  [{ ' ': ['whole'] }, 'non-empty name'],
  [{ milk: [''] }, 'non-empty options'],
  [{ milk: [] }, 'non-empty options'],
  [{ milk: ['oat', ' oat '] }, 'Options for milk must be unique'],
  [{ milk: ['oat'], ' milk ': ['whole'] }, 'Customization names must be unique'],
  [{ 'milk\0': ['oat'] }, 'non-empty name'],
  [{ milk: ['oat\0'] }, 'non-empty options'],
] satisfies [Record<string, string[]>, string][])('rejects invalid customizations %j before sending JSON', (schema, message) => {
  expect(customizationSchema(customizationsFromSchema(schema)).error).toContain(message)
})

it('keeps special object keys as customizations and normalizes surrounding whitespace', () => {
  const result = customizationSchema(customizationsFromSchema(JSON.parse('{"__proto__":[" oat ","whole"]," size ":["large"]}')))
  expect(JSON.stringify(result.schema)).toBe('{"__proto__":["oat","whole"],"size":["large"]}')
})
