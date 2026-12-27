// Two letters on a colour, to know a choice by. Never a logo: those belong to others.

import type { JSX } from 'preact';

export const Letters = (p: { text: string; colour: string }): JSX.Element => (
  <span class="service" style={{ background: p.colour }} aria-hidden="true">
    {p.text}
  </span>
);
