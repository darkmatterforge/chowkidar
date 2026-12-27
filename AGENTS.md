# Working on Chowkidar – the rules for every change

For a person, Claude or any other assistant.

## Code

1. **One package, one job.** Each folder under `internal/` starts with a comment saying what it does. If a change
   needs "and" to describe it, it belongs in two places.
2. **Decisions apart from the outside world.** Rules and planning take the time and the facts as arguments and touch
   no clock, network or disk (`rules`, `tell`), so every case has a fast test. Talking to Docker, services and disk
   sits in thin packages around them (`docker`, `send`, `store`).
3. **Shared code lives once.** Before writing a helper, look for it. The second use moves it to the package that owns
   the idea; there is no `utils`.
4. **Readable first.** Plain names, short functions, early returns. Every exported name has a comment. Comments say
   what and why, never the history of a change.
5. **No dead code**, no commented-out code, no one-off scripts, no setting that nothing reads.
6. **Errors are sentences** that say what went wrong and, where possible, what to do. A secret never appears in an
   error, a log or a web answer: use `secret.Text`.
7. **Everything a person set or did survives a restart.** Save first, then act.
8. **Our own code.** Read other projects for ideas; never copy from them.

9. **Formatted by tools.** `gofmt` for Go, with lines of 160 at most; Biome for the pages (`npm run fix` in `ui/`).
   Both are checked, so nobody argues about it. A linter rule is turned off in `ui/biome.json`, never in a file.

## Pages

- **Styles** have a file for each part of the page, in `ui/src/styles`. A rule for phones sits in the same file as what
  it changes. Sizes of text, roundings and colours are the variables at the top of `base.css`; no others.
- **No product names** in examples or pictures: this is a public project. Use plain words, such as `photos`.
- **Wording** is that of a professional product, in the pages, the messages and the server's answers alike. Labels are
  short nouns (`Check interval`, `Maximum attempts`), buttons are verbs (`Run test`), hints are one plain sentence. No
  chat or jokes, no "I" or "me", no "it" without a name before it. One word for each thing: check, recovery action,
  attempt, notify, credentials, update, roll back, enable, disable, delete.
- **What happened** has its icon and colour from `parts/picture.tsx`, everywhere.
- **What someone may do** is asked with `canAct` and `canChange`. A button they may not press isn't shown, and the
  server refuses it as well: every address says who may use it in `internal/web/web.go`.

## Layout

| Folder | Job |
| --- | --- |
| `cmd/chowkidar` | Starts everything and stops it cleanly |
| `internal/rules` | When an app is failing, when to fix it, wait, or give up; who looks after it |
| `internal/watch` | Follows every host on its own and applies the rules |
| `internal/docker` | Reads and controls one Docker host |
| `internal/kube` | Reads and controls one Kubernetes cluster |
| `internal/certs` | Turns pasted certificates into a secure connection |
| `internal/probe` | Looks at things outside Docker: websites, databases, ports, names, scripts |
| `internal/measure` | Notes what each app uses and how fast it answers, for the charts |
| `internal/act` | Carries out a fix on the right host |
| `internal/script` | Runs the scripts people write |
| `internal/tell` | Decides who hears what, and when |
| `internal/send` | Delivers one message through one service |
| `internal/press` | Hears the Restart button in Telegram messages |
| `internal/registry` | Asks an image registry for newer versions |
| `internal/update` | Finds newer images, installs them on a schedule, and goes back when one is unhealthy |
| `internal/settings` | Everything a person can set, its defaults, and what is wrong with it |
| `internal/maintenance` | When a maintenance window is open |
| `internal/store` | The SQLite file: records, decisions, uptime, settings |
| `internal/sso` | Signs people in with their own OpenID Connect server |
| `internal/web` | Sign-in, the answers the pages ask for, and the pages themselves |
| `internal/logfile` | One log file a day, and the old ones removed |
| `internal/secret` | Keeps passwords sealed and out of sight |
| `internal/legacy` | Brings a setup from 0.x across |
| `ui` | The pages: TypeScript and Preact in `ui/src`, built into `ui/dist` |

Version 0.x is on `main` until 1.0 is released; look there for how it did something.

## Tests and checks

- A change comes with its test, named after the behaviour it protects. A fixed fault gets a test that fails without
  the fix.
- `./check.sh` must pass: formatting, vet, the linter, and all tests with the race detector.
- `./test.sh` works through the pages in a browser against a real Docker, on a desktop and a phone.
- The tests that need a real Docker are behind a tag: `go test -tags docker ./internal/docker ./internal/probe`.
- Those that need a real Kubernetes cluster are run by `./test-cluster.sh`, against the one `kubectl` points at. They
  make a namespace `e2e` and remove it.

## Changes

- Work on `feature/v1`. Nothing is merged into `main` until Ashish says so.
- Conventional Commits, as Ashish Raj <ashishraj09@gmail.com>, with no AI author or co-author lines.
- The old app is the reference: no feature goes missing. A difference, however small, is written in the list of
  changes with its reason and needs a yes.
- Docs move with the code.
