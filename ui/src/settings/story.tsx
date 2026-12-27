// Shows what one problem looks like in a chat, with the choice that is made above it.

import type { JSX } from 'preact';

export function Story({ level }: { level: string }): JSX.Element {
  const quiet = level === 'needed',
    all = level === 'everything';
  const steps = [
    {
      when: 'Something breaks',
      title: quiet ? '' : 'photos is unhealthy',
      text: all ? 'Trying to fix it, try 1.' : 'Trying to fix it.',
      tone: 'down',
    },
    {
      when: 'It fixes itself',
      title: quiet ? '' : 'photos is fine again',
      text: 'It took one try and 6 minutes. This replaces the message before.',
      tone: 'ok',
    },
    { when: 'Or it can’t be fixed', title: 'photos needs you', text: 'Unhealthy, and every try was used. Since 14:05.', tone: 'down' },
  ];
  return (
    <div class="panel story" aria-live="polite">
      <h3>What you’ll get</h3>
      <div>
        {steps.map((s) => (
          <div key={s.when} class={s.title ? '' : 'none'}>
            <p class="mute small">{s.when}</p>
            <div class="bubble">
              <strong>
                <span class={`dot square ${s.title ? s.tone : 'none'}`} aria-hidden="true" />
                {s.title || 'No message'}
              </strong>
              <p>{s.title ? s.text : 'You asked to hear only when you’re needed.'}</p>
            </div>
          </div>
        ))}
      </div>
    </div>
  );
}
