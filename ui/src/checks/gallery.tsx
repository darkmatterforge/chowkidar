// The first step of a new check: what it looks at. The choice stays on top of the form.

import type { JSX } from 'preact';
import { link } from '../lib/router';
import { Letters } from '../parts/letters';
import { CHECK_KINDS, type Kind, slugOf } from './kinds';

const NEW = '/settings/checks/new';

export function Gallery(): JSX.Element {
  return (
    <section aria-labelledby="gallery">
      <h3 id="gallery" class="gallery-title">
        What do you want to check?
      </h3>
      <div class="gallery">
        {CHECK_KINDS.flatMap((k) => {
          const option = <Option key={k.key} to={`${NEW}/${slugOf(k)}`} badge={k.badge} title={k.title} about={k.about} />;
          return k.key
            ? option
            : [
                option,
                <Option
                  key="host"
                  to="/settings/hosts/new"
                  badge={['HO', '#4A5BC4']}
                  title="Host"
                  about="Whether Docker or a Kubernetes cluster answers"
                />,
              ];
        })}
      </div>
    </section>
  );
}

function Option(p: { to: string; badge: Kind['badge']; title: string; about: string }): JSX.Element {
  return (
    <a class="option" {...link(p.to)}>
      <Letters text={p.badge[0]} colour={p.badge[1]} />
      <span>
        <strong>{p.title}</strong>
        <span class="mute">{p.about}</span>
      </span>
    </a>
  );
}

/** What was chosen, and the way back to the choice. */
export function Chosen({ kind }: { kind: Kind }): JSX.Element {
  return (
    <section class="panel chosen" aria-label="Check type">
      <Letters text={kind.badge[0]} colour={kind.badge[1]} />
      <div class="grow">
        <strong>{kind.title}</strong>
        <p class="mute small">{kind.about}</p>
      </div>
      <a class="button" {...link(NEW)}>
        Change type
      </a>
    </section>
  );
}
