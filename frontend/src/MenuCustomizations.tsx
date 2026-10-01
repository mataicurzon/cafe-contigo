import { Button } from '@heroui/react'

import { newChoice, type Customization } from './customizationForm'

export function MenuCustomizations({ value, onChange, disabled }: {
  value: Customization[]; onChange: (value: Customization[]) => void; disabled: boolean
}) {
  function update(id: string, changes: Partial<Customization>) {
    onChange(value.map((customization) => customization.id === id ? { ...customization, ...changes } : customization))
  }

  return <fieldset className="menu-customizations" disabled={disabled}>
    <legend>Item customizations</legend>
    <p className="subtle-copy">Add choices such as milk or size. Guests start with the default option you select.</p>
    {value.length === 0 && <p className="subtle-copy">No customizations. Guests can order this item as is.</p>}
    {value.map((customization, index) => <fieldset className="menu-customization" key={customization.id}>
      <legend>Customization {index + 1}</legend>
      <label className="field"><span>Customization name</span><input value={customization.name} placeholder="e.g. Milk" onChange={(event) => update(customization.id, { name: event.target.value })} /></label>
      {customization.choices.map((choice, choiceIndex) => <div className="menu-customization-option" key={choice.id}>
        <label className="field"><span>Option {choiceIndex + 1}</span><input value={choice.value} placeholder="e.g. Oat" onChange={(event) => update(customization.id, { choices: customization.choices.map((current) => current.id === choice.id ? { ...current, value: event.target.value } : current) })} /></label>
        <Button type="button" size="sm" variant="tertiary" isDisabled={disabled} aria-label={`Remove option ${choiceIndex + 1}`} onPress={() => {
          const choices = customization.choices.filter(({ id }) => id !== choice.id)
          update(customization.id, { choices, defaultID: customization.defaultID === choice.id ? choices[0]?.id ?? '' : customization.defaultID })
        }}>Remove</Button>
      </div>)}
      <Button type="button" size="sm" variant="secondary" isDisabled={disabled} onPress={() => {
        const choice = newChoice()
        update(customization.id, { choices: [...customization.choices, choice], defaultID: customization.defaultID || choice.id })
      }}>Add option</Button>
      <label className="field"><span>Default option</span><select value={customization.defaultID} disabled={disabled || !customization.choices.length} onChange={(event) => update(customization.id, { defaultID: event.target.value })}>
        {!customization.choices.length && <option value="">Add an option first</option>}
        {customization.choices.map((choice, at) => <option key={choice.id} value={choice.id}>{choice.value.trim() || `Option ${at + 1}`}</option>)}
      </select></label>
      <Button type="button" size="sm" variant="tertiary" isDisabled={disabled} onPress={() => onChange(value.filter(({ id }) => id !== customization.id))}>Remove customization</Button>
    </fieldset>)}
    <Button type="button" variant="secondary" isDisabled={disabled} onPress={() => {
      const choice = newChoice()
      onChange([...value, { id: crypto.randomUUID(), name: '', choices: [choice], defaultID: choice.id }])
    }}>Add customization</Button>
  </fieldset>
}
