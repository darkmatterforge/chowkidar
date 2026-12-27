// Shows what one problem looks like in a chat, with the choice that is made above it.

import type { JSX } from 'preact';

export function Story({ level }: { level: string }): JSX.Element {
  const quiet = level === 'needed',
    all = level === 'everything';
  const steps = [
    {
      when: 'Problem detected',
      title: quiet ? '' : 'photos is unhealthy',
      text: all ? 'Recovery in progress, attempt 1.' : 'Recovery in progress.',
      tone: 'down',
    },
    {
      when: 'Recovered automatically',
      title: quiet ? '' : 'photos recovered',
      text: 'Recovered after 1 attempt in 6 minutes. Replaces the previous message.',
      tone: 'ok',
    },
    { when: 'Recovery failed', title: 'photos needs attention', text: 'Unhealthy, all recovery attempts used. Since 14:05.', tone: 'down' },
  ];
  return (
    <div class="panel story" aria-live="polite">
      <h3>Message preview</h3>
      <div>
        {steps.map((s) => (
          <div key={s.when} class={s.title ? '' : 'none'}>
            <p class="mute small">{s.when}</p>
            <div class="bubble">
              <strong>
                <span class={`dot square ${s.title ? s.tone : 'none'}`} aria-hidden="true" />
                {s.title || 'No message'}
              </strong>
              <p>{s.title ? s.text : 'Not sent at this notification level.'}</p>
            </div>
          </div>
        ))}
      </div>
    </div>
  );
}
