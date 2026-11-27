export type OutputState = { hdmi: boolean; sdi: boolean };

export default function OutputControls({ alias, state, disabled, onChange }: {
  alias: string; state?: OutputState; disabled: boolean;
  onChange: (output: 'hdmi' | 'sdi', enabled: boolean) => void;
}) {
  return <fieldset className="output-controls" disabled={disabled || !state} aria-label={`Wyjścia LUT: ${alias}`}>
    <legend>LUT na wyjściach</legend>
    {(['hdmi', 'sdi'] as const).map(output => <label key={output} title={!state ? 'Stan wyjść nie został odczytany' : undefined}>
      <input type="checkbox" checked={state?.[output] ?? false} aria-checked={state ? state[output] : 'mixed'}
        ref={input => { if (input) input.indeterminate = !state; }}
        onChange={event => onChange(output, event.target.checked)}/>
      <span>{output.toUpperCase()}</span>
    </label>)}
  </fieldset>;
}
