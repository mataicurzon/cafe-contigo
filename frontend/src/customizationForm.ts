type Choice = { id: string; value: string }
export type Customization = { id: string; name: string; choices: Choice[]; defaultID: string }

// These IDs only identify editor rows and never leave the browser.
// A counter works on HTTP too, where crypto.randomUUID is unavailable.
let nextRowID = 0
function rowID(): string {
  return `menu-row-${++nextRowID}`
}

export function newChoice(value = ''): Choice {
  return { id: rowID(), value }
}

export function newCustomization(name = '', values: string[] = ['']): Customization {
  const choices = values.map((value) => newChoice(value))
  return { id: rowID(), name, choices, defaultID: choices[0]?.id ?? '' }
}

export function customizationsFromSchema(schema: Record<string, string[]>): Customization[] {
  return Object.entries(schema).map(([name, values]) => newCustomization(name, values))
}

export function customizationSchema(customizations: Customization[]): { schema: Record<string, string[]>; error?: undefined } | { error: string; schema?: undefined } {
  const names = customizations.map(({ name }) => name.trim())
  if (names.some((name) => !name || name.includes('\0'))) return { error: 'Give each customization a non-empty name.' }
  if (new Set(names).size !== names.length) return { error: 'Customization names must be unique.' }
  const entries: [string, string[]][] = []
  for (const [index, customization] of customizations.entries()) {
    const values = customization.choices.map(({ value }) => value.trim())
    if (!values.length || values.some((value) => !value || value.includes('\0'))) return { error: `Add non-empty options for ${names[index]}.` }
    if (new Set(values).size !== values.length) return { error: `Options for ${names[index]} must be unique.` }
    const defaultIndex = customization.choices.findIndex(({ id }) => id === customization.defaultID)
    if (defaultIndex < 0) return { error: `Choose a default option for ${names[index]}.` }
    // The guest menu uses the first allowed choice as its default.
    entries.push([names[index], [values[defaultIndex], ...values.filter((_, at) => at !== defaultIndex)]])
  }
  return { schema: Object.fromEntries(entries) }
}
