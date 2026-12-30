// Making a check, and changing one: what to watch, what healthy means, what to do when
// it isn't, and who to tell. At the side it says the same in plain words, and tries it.

import type { JSX } from 'preact';
import { useEffect, useId, useState } from 'preact/hooks';
import { api, Refusal } from '../api/client';
import type { Check, Settings, Trial } from '../api/types';
import { useLatest } from '../lib/latest';
import { apps, hostName, lookSoon } from '../lib/live';
import { go, link, parts } from '../lib/router';
import { change, newID, saved } from '../lib/settings';
import { fromSpan, plural, sayEvery } from '../lib/time';
import { keyOf } from '../lib/uptime';
import { OUTSIDE } from '../lib/words';
import { attempt, Choice, Count, confirm, Length, options, Select, say } from '../parts/controls';
import { Chosen, Gallery } from './gallery';
import { ACTIONS, ACTIONS_OUTSIDE, type Kind, kindBy, kindOfSlug, type Rule, startRules } from './kinds';
import { ScriptBox } from './script';
import { FIX, HEALTH, OWN } from './templates';

type Set = (f: (c: Check) => void) => void;

function fresh(s: Settings): Check {
  const n = s.newChecks,
    asked = new URLSearchParams(location.search),
    wanted = asked.get('for'),
    rest = asked.get('rest');
  return {
    id: newID(),
    name: wanted ?? (rest ? `Everything else on ${hostName(rest)}` : ''),
    kind: '',
    off: false,
    paused: false,
    group: '',
    hosts: rest ? [rest] : null,
    match: { names: wanted ? [wanted] : [], label: '', env: '', rest: !!rest },
    healthScript: '',
    memoryBelow: 0,
    action: rest ? '' : 'restart',
    script: '',
    fixApp: { host: '', name: '' },
    tell: [],
    every: n.every,
    badChecks: n.badChecks,
    goodChecks: n.goodChecks,
    maxTries: n.maxTries,
    giveUpAfter: '0s',
    wait: n.wait,
    timeout: n.timeout,
    forgetAfter: n.forgetAfter,
    stuckAfter: '5m0s',
    startStopped: false,
    target: {
      address: '',
      port: '',
      method: '',
      login: '',
      tls: '',
      skipVerify: false,
      database: '',
      query: '',
      record: '',
      server: '',
      script: '',
      expect: null,
    },
  };
}

/** Whether a link asked for a check of certain containers, so there is no kind to choose. */
const prefilled = () => /[?&](for|rest)=/.test(location.search);

export function CheckForm({ id }: { id?: string }): JSX.Element {
  const s = saved.value!.settings,
    old = s.checks?.find((c) => c.id === id);
  const form = useLatest(() => structuredClone(old ?? fresh(s))),
    c = form.now,
    [wrong, setWrong] = useState<string[]>([]),
    [tried, setTried] = useState<Trial | null>(null),
    [busy, setBusy] = useState(false);
  const asked = old ? undefined : kindOfSlug(parts()[3]),
    kind = asked ?? kindBy(c.kind);
  const set: Set = (f) => {
    form.change(f);
    setTried(null);
  };
  // the address says which kind it is, so a refresh and the back button keep it
  useEffect(() => {
    if (asked && asked.key !== form.get().kind)
      set((x) => {
        x.kind = asked.key;
        x.action = asked.key ? '' : 'restart';
        x.target = { ...x.target, expect: startRules(asked), script: asked.key === 'script' ? OWN[0]!.text : '' };
      });
  }, [asked]);
  if (id && !old) return <p class="mute">This check no longer exists.</p>;
  if (!old && !asked && !prefilled()) return <Gallery />;
  const test = async () => {
    setBusy(true);
    try {
      setTried(await api.tryCheck(form.get()));
    } catch (e) {
      say((e as Error).message);
    }
    setBusy(false);
  };
  const keep = async () => {
    const mine = form.get();
    try {
      await change((x) => (x.checks = old ? (x.checks ?? []).map((y) => (y.id === mine.id ? mine : y)) : [...(x.checks ?? []), mine]));
      say(old ? 'Check saved.' : 'Check added.');
      lookSoon();
      go(kind.key === 'heartbeat' && !old ? `/settings/checks/${c.id}` : '/settings/checks');
    } catch (e) {
      setWrong(e instanceof Refusal ? e.problems : [(e as Error).message]);
    }
  };
  const remove = async () => {
    if (
      !(await confirm({
        title: `Delete ${c.name}?`,
        text: 'The apps it covers are no longer monitored, unless another check covers them. Their history is kept.',
        yes: 'Delete',
      }))
    )
      return;
    if (await attempt(() => change((x) => (x.checks = (x.checks ?? []).filter((y) => y.id !== c.id))), `${c.name} deleted.`)) {
      lookSoon();
      go('/settings/checks');
    }
  };
  return (
    <div class="check-form">
      {!old && <Chosen kind={kind} />}
      <section class="panel body" aria-label="Configuration">
        {old && <h3 class="title">{kind.title}</h3>}
        {kind.key ? <Outside c={c} kind={kind} set={set} s={s} beat={saved.value!.beats[c.id]} /> : <Containers c={c} set={set} s={s} />}
        <Fix c={c} set={set} />
        <Timing c={c} set={set} />
        <Tell c={c} set={set} s={s} />
      </section>
      <aside aria-label="Summary and test">
        <div class="panel pad">
          <h3>Summary</h3>
          <p>{plain(c, kind, s)}</p>
        </div>
        <div class="panel pad" aria-live="polite">
          <h3>{busy ? 'Testing' : !tried ? 'Test' : tried.ok ? 'Test passed' : 'Test failed'}</h3>
          {tried && !tried.ok && <p class="note bad">{tried.why}</p>}
          {(tried?.facts ?? []).map((f) => (
            <div key={f.name} class="fact">
              <span>{f.name}</span>
              <b>{f.value}</b>
            </div>
          ))}
          {!tried && <p class="mute">{busy ? 'This takes a few seconds.' : 'Run a test to see the current result before you save.'}</p>}
          <button type="button" class="button full" disabled={busy} onClick={test}>
            {tried ? 'Run again' : 'Run test'}
          </button>
        </div>
        {wrong.length > 0 && (
          <div role="alert" class="wrong">
            {wrong.map((w) => (
              <p key={w}>{w}</p>
            ))}
          </div>
        )}
        <button type="button" class="button main full" onClick={keep}>
          {old ? 'Save check' : 'Add check'}
        </button>
        {old && (
          <button type="button" class="button red full" onClick={remove}>
            Delete check
          </button>
        )}
      </aside>
    </div>
  );
}

function Labelled(p: { label: string; hint?: string; wide?: boolean; children: (id: string) => JSX.Element }): JSX.Element {
  const id = useId();
  return (
    <div class={p.wide ? 'labelled wide' : 'labelled'}>
      <label for={id}>{p.label}</label>
      {p.children(id)}
      {p.hint && <p class="mute small">{p.hint}</p>}
    </div>
  );
}

function Text(p: {
  label: string;
  hint?: string;
  wide?: boolean;
  value: string;
  placeholder?: string;
  set: (v: string) => void;
  list?: string[];
}): JSX.Element {
  return (
    <Labelled label={p.label} hint={p.hint} wide={p.wide}>
      {(id) => (
        <>
          <input
            class="field"
            id={id}
            value={p.value}
            placeholder={p.placeholder}
            list={p.list && `${id}-list`}
            autocomplete="off"
            spellcheck={false}
            onInput={(e) => p.set(e.currentTarget.value)}
          />
          {p.list && (
            <datalist id={`${id}-list`}>
              {p.list.map((v) => (
                <option key={v} value={v} />
              ))}
            </datalist>
          )}
        </>
      )}
    </Labelled>
  );
}

const groupNames = () => [...new Set(apps.value.map((a) => a.group).filter(Boolean))].sort();

/** Which containers, and what healthy means for them. */
function Containers({ c, set, s }: { c: Check; set: Set; s: Settings }): JSX.Element {
  const m = c.match,
    [by, setBy] = useState(m.rest ? 'rest' : m.label && !m.names?.length ? 'label' : m.env && !m.names?.length ? 'env' : 'names');
  const boxes = by === 'all' ? ['names', 'label', 'env'] : [by];
  const names = (m.names ?? []).join(', ');
  const [typed, setTyped] = useState(names); // a trailing comma must survive typing
  return (
    <>
      <div class="fields">
        <Text label="Name" value={c.name} placeholder="Media stack" set={(v) => set((x) => (x.name = v))} />
        <Text label="Dashboard group" value={c.group} placeholder="Automatic" list={groupNames()} set={(v) => set((x) => (x.group = v))} />
        <Labelled label="Match by">
          {(id) => (
            <Select
              id={id}
              value={by}
              options={options({
                names: 'Container name',
                label: 'Label',
                env: 'Environment variable',
                all: 'All of the above',
                rest: 'Apps not covered by another check',
              })}
              pick={(v) => {
                setBy(v);
                set(
                  (x) =>
                    (x.match =
                      v === 'all'
                        ? { ...x.match, rest: false }
                        : {
                            names: v === 'names' ? x.match.names : [],
                            label: v === 'label' ? x.match.label : '',
                            env: v === 'env' ? x.match.env : '',
                            rest: v === 'rest',
                          }),
                );
              }}
            />
          )}
        </Labelled>
        {s.hosts.length > 1 && (
          <Labelled label="Host">
            {(id) => (
              <Select
                id={id}
                value={!c.hosts?.length ? '' : c.hosts.length === 1 ? c.hosts[0]! : 'some'}
                options={[
                  { value: '', label: 'All hosts' },
                  ...s.hosts.map((h) => ({ value: h.id, label: h.name })),
                  ...((c.hosts?.length ?? 0) > 1 ? [{ value: 'some', label: c.hosts!.map(hostName).join(', ') }] : []),
                ]}
                pick={(v) => v !== 'some' && set((x) => (x.hosts = v ? [v] : null))}
              />
            )}
          </Labelled>
        )}
        {boxes.includes('names') && (
          <Text
            wide
            label="Container names"
            hint="Comma-separated. Partial names match, including containers added later. On Kubernetes, include the namespace, as in media/photos"
            value={typed}
            placeholder="photos, music, backup"
            list={apps.value.filter((a) => !a.kind).map((a) => a.name)}
            set={(v) => {
              setTyped(v);
              set(
                (x) =>
                  (x.match.names = v
                    .split(',')
                    .map((n) => n.trim())
                    .filter(Boolean)),
              );
            }}
          />
        )}
        {boxes.includes('label') && (
          <Text
            wide
            label="Label"
            hint="Matches any part of name=value"
            value={m.label}
            placeholder="com.docker.compose.project=media"
            set={(v) => set((x) => (x.match.label = v.trim()))}
          />
        )}
        {boxes.includes('env') && (
          <Text
            wide
            label="Environment variable"
            hint="Matches any part of NAME=value"
            value={m.env}
            placeholder="WATCH=yes"
            set={(v) => set((x) => (x.match.env = v.trim()))}
          />
        )}
      </div>
      <div>
        <h4>Health criteria</h4>
        <Tick on fixed label="Running and not crashed" />
        <Tick
          on={!c.healthScript}
          label="Reported healthy by the host. On Docker, this requires a health check in the image"
          flip={() => set((x) => (x.healthScript = x.healthScript ? '' : HEALTH[0]!.text))}
        />
        <Tick on={c.startStopped} label="Not stopped, even intentionally" flip={() => set((x) => (x.startStopped = !x.startStopped))} />
        <Tick
          on={c.memoryBelow > 0}
          label="Memory usage below, as a percentage of its limit"
          flip={() => set((x) => (x.memoryBelow = x.memoryBelow ? 0 : 90))}
        >
          <Count
            label="Memory limit, percent"
            value={c.memoryBelow || 90}
            min={1}
            disabled={!c.memoryBelow}
            set={(v) => set((x) => (x.memoryBelow = Math.min(v, 100)))}
          />
        </Tick>
        <Tick
          on={!!c.healthScript}
          label="Custom health script, instead of the host’s status"
          flip={() => set((x) => (x.healthScript = x.healthScript ? '' : HEALTH[0]!.text))}
        />
        {c.healthScript && (
          <ScriptBox
            label="Health script"
            hint="Exit code 0 means healthy. The last line of output is shown on the dashboard."
            value={c.healthScript}
            templates={HEALTH}
            on={firstMatch(c)}
            set={(v) => set((x) => (x.healthScript = v))}
          />
        )}
      </div>
    </>
  );
}

const firstMatch = (c: Check) => apps.value.find((a) => a.host !== OUTSIDE && (c.match.names ?? []).some((n) => a.name.includes(n)));

function Tick(p: { on: boolean; label: string; fixed?: boolean; flip?: () => void; children?: JSX.Element | false }): JSX.Element {
  return (
    <div class="rule">
      <label class="tick">
        <input type="checkbox" checked={p.on} disabled={p.fixed} onChange={p.flip} />
        {p.label}
      </label>
      {p.children}
    </div>
  );
}

/** A thing outside Docker: where it is, and what a good answer looks like. */
function Outside({ c, kind, set, s, beat }: { c: Check; kind: Kind; set: Set; s: Settings; beat?: string }): JSX.Element {
  const t = c.target,
    expect = t.expect ?? {};
  const rule = (r: Rule, v: string | undefined) =>
    set((x) => {
      const all = { ...x.target.expect };
      if (v === undefined) delete all[r.key];
      else all[r.key] = v;
      x.target.expect = all;
    });
  return (
    <>
      <div class="fields">
        <Text label="Name" value={c.name} placeholder={kind.name} set={(v) => set((x) => (x.name = v))} />
        <Text label="Dashboard group" value={c.group} placeholder={kind.group} list={groupNames()} set={(v) => set((x) => (x.group = v))} />
        {kind.fields.map((f) =>
          f.options ? (
            <Labelled key={f.key} label={f.label} hint={f.hint}>
              {(id) => <Select id={id} value={t[f.key]} options={f.options!} pick={(v) => set((x) => (x.target[f.key] = v))} />}
            </Labelled>
          ) : (
            <Text
              key={f.key}
              wide={f.wide}
              label={f.label}
              hint={f.hint}
              placeholder={f.placeholder}
              value={t[f.key]}
              set={(v) => set((x) => (x.target[f.key] = v.trim()))}
            />
          ),
        )}
        {kind.login && (
          <Labelled label="Credentials" hint="Stored encrypted. A read-only account is sufficient">
            {(id) => (
              <Select
                id={id}
                value={t.login}
                options={[
                  { value: '', label: 'None' },
                  ...(s.logins ?? []).map((l) => ({ value: l.id, label: l.name })),
                  { value: 'new', label: 'Add credentials…' },
                ]}
                pick={(v) => (v === 'new' ? go('/settings/logins/new') : set((x) => (x.target.login = v)))}
              />
            )}
          </Labelled>
        )}
      </div>
      {kind.key === 'script' && (
        <ScriptBox
          label="Script"
          hint="Runs inside the Chowkidar container. The last line of output is shown on the dashboard."
          value={t.script}
          templates={OWN}
          set={(v) => set((x) => (x.target.script = v))}
        />
      )}
      {kind.key === 'heartbeat' && (
        <div class="beat">
          <h4>Heartbeat URL</h4>
          {beat ? (
            <>
              <code>curl -fsS {beat}</code>
              <p class="mute small">Run this command when the job finishes. Append ?ok=0 to the URL to report a failure.</p>
            </>
          ) : (
            <p class="mute">Generated when the check is added.</p>
          )}
        </div>
      )}
      <div>
        <h4>Health criteria</h4>
        {kind.rules.map((r) => {
          const on = r.key in expect;
          return (
            <div key={r.key}>
              <Tick on={on} label={r.label} flip={() => rule(r, on ? undefined : (r.value ?? ''))}>
                {r.value !== undefined && (
                  <input
                    class="field"
                    aria-label={r.label}
                    disabled={!on}
                    value={expect[r.key] ?? r.value}
                    onInput={(e) => rule(r, e.currentTarget.value)}
                  />
                )}
              </Tick>
              {r.ask && on && (
                <Text
                  wide
                  label={r.ask.label}
                  placeholder={r.ask.placeholder}
                  value={t[r.ask.key]}
                  set={(v) => set((x) => (x.target[r.ask!.key] = v))}
                />
              )}
            </div>
          );
        })}
        {(kind.key === 'http' || t.tls === 'require') && (
          <Tick
            on={t.skipVerify}
            label="Skip certificate verification. For testing only"
            flip={() => set((x) => (x.target.skipVerify = !x.target.skipVerify))}
          />
        )}
      </div>
    </>
  );
}

/** The names of the hosts a check covers where it may not fix anything. */
const handsOff = (c: Check) =>
  (saved.value?.settings.hosts ?? [])
    .filter((h) => h.handsOff && !h.off && (!c.hosts?.length || c.hosts.includes(h.id)))
    .map((h) => h.name);

function Fix({ c, set }: { c: Check; set: Set }): JSX.Element {
  const boxes = apps.value.filter((a) => a.host !== OUTSIDE && !a.kind);
  return (
    <div>
      <h4>On failure</h4>
      <Choice
        label="Action"
        value={c.action}
        options={options(c.kind ? ACTIONS_OUTSIDE : ACTIONS).sort((a, b) => Number(!!b.value && !c.kind) - Number(!!a.value && !c.kind))}
        pick={(v) =>
          set((x) => {
            x.action = v;
            if (v === 'script' && !x.script) x.script = FIX[0]!.text;
          })
        }
      />
      {!c.kind && !!c.action && handsOff(c).length > 0 && (
        <p class="mute small">
          On {handsOff(c).join(' and ')}, checks only notify. Recovery actions can be enabled in the host’s settings.
        </p>
      )}
      {!!c.kind && c.action === 'restart' && (
        <Labelled label="Container">
          {(id) => (
            <Select
              id={id}
              value={c.fixApp.name && keyOf(c.fixApp.host, c.fixApp.name)}
              options={[
                { value: '', label: 'Select a container' },
                ...boxes.map((a) => ({ value: keyOf(a.host, a.name), label: `${a.name} on ${hostName(a.host)}` })),
              ]}
              pick={(v) =>
                set((x) => {
                  const a = boxes.find((b) => keyOf(b.host, b.name) === v);
                  x.fixApp = { host: a?.host ?? '', name: a?.name ?? '' };
                })
              }
            />
          )}
        </Labelled>
      )}
      {c.action === 'script' && (
        <ScriptBox
          label="Recovery script"
          hint="$1 is the container ID and $2 is its name. Exit code 0 means success."
          value={c.script}
          templates={FIX}
          on={firstMatch(c)}
          set={(v) => set((x) => (x.script = v))}
        />
      )}
    </div>
  );
}

function Timing({ c, set }: { c: Check; set: Set }): JSX.Element {
  const fixes = !!c.action;
  const length = (label: string, key: 'every' | 'wait' | 'timeout' | 'forgetAfter' | 'giveUpAfter' | 'stuckAfter', none?: string) => (
    <Labelled label={label}>{(id) => <Length id={id} span={c[key]} none={none} set={(v) => set((x) => (x[key] = v))} />}</Labelled>
  );
  const count = (label: string, key: 'badChecks' | 'goodChecks' | 'maxTries', none?: string) => (
    <Labelled label={label}>
      {(id) => <Count id={id} value={c[key]} min={none ? 0 : 1} none={none} set={(v) => set((x) => (x[key] = v))} />}
    </Labelled>
  );
  return (
    <div>
      <h4>Schedule and thresholds</h4>
      <div class="fields small">
        {length('Check interval', 'every')}
        {count('Failure threshold', 'badChecks')}
        {count('Recovery threshold', 'goodChecks')}
        {fixes && count('Maximum attempts', 'maxTries', 'Unlimited')}
        {fixes && length('Maximum duration', 'giveUpAfter', 'No limit')}
        {fixes && length('Reset attempts after', 'forgetAfter')}
        {fixes && length('Delay between attempts', 'wait', 'No delay')}
        {length(c.kind ? 'Response timeout' : 'Action timeout', 'timeout')}
        {!c.kind && length('Restart loop alert after', 'stuckAfter')}
      </div>
    </div>
  );
}

function Tell({ c, set, s }: { c: Check; set: Set; s: Settings }): JSX.Element {
  const agents = s.agents ?? [];
  return (
    <div>
      <h4>Notify</h4>
      {!agents.length && (
        <p class="mute">
          No notification agents yet. <a {...link('/settings/notifications/new')}>Add agent</a>
        </p>
      )}
      <div class="many">
        {agents.map((a) => {
          const on = a.everyCheck || !!c.tell?.includes(a.id);
          return (
            <label key={a.id} class="tick" title={a.everyCheck ? 'This agent receives alerts for every check' : undefined}>
              <input
                type="checkbox"
                checked={on}
                disabled={a.everyCheck}
                onChange={() => set((x) => (x.tell = on ? (x.tell ?? []).filter((t) => t !== a.id) : [...(x.tell ?? []), a.id]))}
              />
              {a.name}
            </label>
          );
        })}
      </div>
    </div>
  );
}

/** The whole check as one sentence or two. */
function plain(c: Check, kind: Kind, s: Settings): string {
  const and = (l: string[]) => (l.length > 1 ? `${l.slice(0, -1).join(', ')} and ${l.at(-1)}` : (l[0] ?? ''));
  const low = (t: string) => (/^[A-Z]{2}/.test(t) ? t : t.charAt(0).toLowerCase() + t.slice(1));
  const names = c.match.names ?? [],
    what = kind.key
      ? kind.what(c.target)
      : c.match.rest
        ? 'every app not covered by another check'
        : names.length
          ? `containers with ${names.length > 1 ? and(names).replace(/ and ([^ ]+)$/, ' or $1') : names[0]} in the name`
          : c.match.label || c.match.env
            ? `containers with ${c.match.label || c.match.env}`
            : '';
  if (!what) return 'Enter what to match to see a summary of this check.';
  const good = kind.key
    ? kind.rules
        .filter((r) => r.key in (c.target.expect ?? {}))
        .map((r) => low(r.label) + (r.value === undefined ? '' : ` ${c.target.expect![r.key]}`))
    : [
        c.healthScript ? 'the health script succeeds' : 'the host reports it healthy',
        ...(c.startStopped ? ['running'] : []),
        ...(c.memoryBelow ? [`memory usage below ${c.memoryBelow}%`] : []),
      ];
  const told = (s.agents ?? []).filter((a) => a.everyCheck || c.tell?.includes(a.id)).map((a) => a.name);
  const act =
    {
      '': '',
      restart: `restart ${kind.key ? c.fixApp.name || 'a container' : 'it'}`,
      start: 'start it',
      stop: 'stop it',
      script: 'run the recovery script',
    }[c.action] ?? '';
  const tell = told.length ? `notify ${and(told)}` : 'show it on the dashboard only';
  const failed = `After ${plural(c.badChecks, 'failed check')}${c.badChecks > 1 ? ' in a row' : ''}`;
  const endless = !c.maxTries && !fromSpan(c.giveUpAfter),
    limit = c.maxTries ? `, up to ${plural(c.maxTries, 'time')}` : endless ? ' until it recovers' : '';
  const then = act ? `${act}${limit}. ${endless ? 'After 3 failed attempts' : 'If that fails'}, ${tell}` : tell;
  return `Checks ${what} every ${sayEvery(fromSpan(c.every))}. Healthy when: ${good.join(', ') || 'it responds'}. ${failed}, ${then}.`;
}
