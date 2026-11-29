# Concepts Brief — Hatch "Agents / Development" view

- Author: Mike Henken
- Date: 2026-11-22
- Status: Concepts brief (pre-draft). Produced with the EGM brainstorm flow.
- Artifact path: `kit-app-spike/docs/designs/concepts_brief.md`

## Problem statement

The phone runs six agent CLIs (Claude Code, Codex, Gemini, Cursor, OpenCode,
Copilot) that share one canonical config: skills in `~/.agents/skills/`,
subagents in `~/.agents/agents/`, rules in `~/.agents/AGENTS.md`, and MCP
connectors wired per harness. Today that config is managed only from a shell:
editing curated lists and pinned commits in `fold7/setup/fold-ubuntu-skills.sh`,
re-running it, then hand-logging the change in `implementation.md` and
`fold7-state`. There is no runtime view of what is actually installed, no way to
add or disable a skill / subagent / rule / connector from the phone, and no
check that each harness truly loads what the canonical folder claims. Verifying
that (the "does Cursor actually see this skill" checks) is manual and
intermittent.

Hatch already surfaces the rest of the machine (Services, Processes, Modules,
Config, Device, Security, Docs, Secrets) over the `kitd` HTTP API. The agent
layer is the one major subsystem it does not yet show or control.

## Working hypothesis (anchored)

Add an **Agents / Development** screen to Hatch backed by new `kitd`
`/v1/agents/*` endpoints that read and mutate the shared-agents system through
the same idempotent path the setup script already uses — so skills, subagents,
rules, and MCP connectors can be listed, inspected, added, and disabled from the
phone, with a per-harness health check and an automatic audit trail. Mutations
go through the install script / a recorded manifest rather than ad-hoc file
edits, so the state stays reproducible and matches the "one canonical folder,
pinned sources" model already in place.

## Consumers and hard constraints

- **Consumer:** one operator (you), on-device, usually one-handed on the Fold 7
  cover or inner screen. Not multi-tenant.
- **Trust:** skills and subagents are instructions agents execute. Adding a
  third-party one is equivalent to adding code. The current runbook already
  mandates "review what the new content does before enabling it." The UI must not
  make it *easier* to enable unreviewed instructions than the shell does.
- **Secrets:** MCP connectors often need secrets. Values must only flow through
  the `fold7-secrets` broker. The app must never display or accept a pasted
  secret value (global rule).
- **No root / proot limits:** `wrangler dev` and similar do not run; live-load
  verification of a CLI must tolerate headless quirks (e.g. `cursor-agent`
  needing `--trust` and `--output-format stream-json`).
- **kitd is localhost + token-gated:** browser requests are refused; the app
  holds the token. Any new endpoints inherit that.
- **EGM lives as a plugin, not in `~/.agents`:** the three supported harnesses
  (Claude Code, Codex, Gemini) install EGM via their own plugin mechanism. So the
  agent layer now has *two* kinds of thing to manage: the canonical `~/.agents`
  set, and per-harness plugins. (See Open decision 6.)

## Current state (how it is done today)

- `fold7/setup/fold-ubuntu-skills.sh`: pins vendor clones, copies curated skill
  lists into `~/.agents/skills/`, symlinks into `~/.claude/skills/`, installs the
  subagent set into `~/.agents/agents/` with per-harness symlinks and generated
  OpenCode copies, wires MCP servers (context7, artex, fold7-secrets) into each
  harness config.
- Rules: hand-written `~/.agents/AGENTS.md`; `~/.claude/CLAUDE.md` is one line
  pointing at it.
- Verification: manual (`ls ~/.claude/skills`, live headless sessions asking each
  CLI to name its skills), recorded in `runbooks/skills.md`.

## Proposed surface (plain description)

New Compose screen `AgentsScreen` (a `Screen.Agents` nav entry), four manager
sections plus two actions:

1. **Skills** — list canonical skills with source + which harnesses load each;
   add from a known source, disable, remove.
2. **Subagents** — same, for `~/.agents/agents/`.
3. **Rules** — view/edit `~/.agents/AGENTS.md` (and optionally per-repo rules).
4. **Connectors (MCP)** — list MCP servers per harness, their wired/connected
   state, toggle; secret-backed ones link to the Secrets screen, never show
   values.
5. **Doctor** — per-harness health: symlinks intact, canonical vs actually-loaded
   drift (reuses the idea behind EGM's drift report).
6. **Sync** — run the idempotent install path and show the diff/result.

New `kitd` endpoints (shape, not final): `GET /v1/agents` (inventory + health),
`GET|POST|DELETE /v1/agents/skills`, `.../subagents`, `GET|PUT /v1/agents/rules`,
`GET|POST|DELETE /v1/agents/connectors`, `POST /v1/agents/sync`,
`POST /v1/agents/doctor`. These wrap the existing script/config mechanisms.

## Scope / Non-goals

- **In:** read + add + disable + remove for skills, subagents, rules, connectors;
  health/doctor; audit log; EGM-plugin management for the 3 supported harnesses
  (pending Open decision 6).
- **Out (for v1):** authoring new skills from scratch in-app; Cursor/OpenCode EGM
  support (EGM does not support them); multi-device; editing arbitrary harness
  internals; running `wrangler dev`-class commands.

## Decided inputs (already chosen, not up for goldfish debate)

- EGM install = **plain official marketplace install**, **Claude Code + Codex +
  Gemini only**. Cursor/OpenCode deliberately excluded (unsupported upstream).
- Hatch Agents view = **full manager** (read + write), mutating via the install
  script path.
- Process = **spec-first**, using EGM itself.

## Open architecture decisions (for the draft phase — author decides, not ranked here)

1. **Mutation source of truth.** (a) kitd edits the setup script's pinned
   lists then runs it; (b) kitd edits `~/.agents` directly and records a
   manifest; (c) hybrid (script for curated sources, direct for one-offs).
2. **Add-new-skill trust gate.** How unreviewed third-party content is vetted
   before it can load: in-app manual review step; source allowlist only; a
   staged "present but disabled until reviewed" state.
3. **Connector secrets flow.** Confirm: connectors only ever reference
   `fold7-secrets` names; app never reads values; add-connector that needs a
   secret routes to the Secrets screen first.
4. **Live-load verification depth.** Symlink/file check only vs actually
   spawning each CLI headless to confirm load (slow, proot-fragile) vs a cached
   periodic check.
5. **Rules editing scope.** Global `~/.agents/AGENTS.md` only, or per-repo
   `AGENTS.md`/`.agents/` too.
6. **Plugins vs canonical set.** Does the Agents view also manage per-harness
   plugins (install/enable/disable, e.g. EGM), or only the `~/.agents` canonical
   set with plugins shown read-only?

## Visible risks and limits (seed for goldfish)

- Mutating a live agent system from a phone UI can brick every CLI at once (bad
  AGENTS.md, broken symlink, removed skill mid-session).
- The app and the canonical config normally live on the phone; this design work
  is happening in a cloud container, so nothing here reaches the device until
  committed and pulled, and the install itself runs on-device.
- EGM goldfish reviewers inherit host instruction files on Codex/Gemini
  (upstream issue #237); the global `AGENTS.md` is a contamination vector. Not
  this feature's bug, but the Rules manager should discourage putting volatile
  task state into global rules.
- Context budget: every skill/subagent adds description text to each session.
  A manager that makes adding easy can quietly bloat every agent's context.
- Doctor that spawns real CLIs is slow and flaky under proot.

## Goldfish review findings (2026-11-22, 6 fresh-context reviewers)

Convergent across all six lenses:

- **YAGNI / build-less (strongest challenge):** This is largely a GUI over
  `ln -s` + a script that already works, for a single operator. `git` already
  gives audit (`git log`) and rollback (`git revert`) for free. The only
  genuinely novel capability is the live-load doctor — which is the one piece
  the author expects to be too flaky to trust. "~90% ceremony." Recommendation:
  ship read-only first; add writes only if you miss them.
- **Source of truth / migration:** "mutations via install-script path"
  (decided) contradicts "mutation source of truth" (open). Multiple writers —
  the script edited in the cloud, `git pull` onto the phone, native `vim` edits,
  and on-device kitd — guarantee drift; the next script run or pull silently
  clobbers. **Idempotent ≠ atomic:** a half-applied run bricks all six CLIs at
  once. An audit *log* is not rollback (it records intent, not prior bytes).
- **Observability:** "actually-loaded" is not observable without spawning the
  CLI; a symlink/file check is structurally blind to rejected frontmatter
  (esp. OpenCode's generated copies), name collisions, and the #237 instruction
  leak. Health must be three-valued (`ok` / `verified-failed` /
  `unverified-stale`), carry a timestamp + source, and log content hashes
  before+after per harness leg plus the initiator (human vs which agent).
- **Cost / tokens:** the dominant cost is the per-session context tax ×6
  harnesses × every session, and a one-tap "add" button is adversarial to the
  lean goal. **Connectors (MCP) are the real sink, not skills** — a connector
  injects its whole tool-schema set into every session (e.g. Resend ~150 tool
  schemas) vs a skill's tens of tokens. Show per-item token weight; put
  connectors on a separate, heavier budget line; enforce a per-harness ceiling.
  Never fan-out a 6-way real-spawn doctor; never verify via a billed model turn.
- **UX:** editing `AGENTS.md` as free text one-handed is the sharpest footgun
  (widest blast radius, feeds all six). Sync must be **dry-run → review →
  apply**, not apply-then-show-diff. No undo / last-known-good is specified, and
  revert must survive a degraded kitd/CLI. Guard mid-session destructive
  actions ("this harness is live"). Type-to-confirm destructive; single-tap
  benign to avoid confirmation-blindness.
- **Security (most serious):** promoting the kitd token from read to
  **read+write of executable agent instructions** makes it the crown-jewel
  credential — any local process that reads the token can install a backdoor
  skill across all six agents, which already hold broad-scope connectors
  (Gmail, Slack, Drive, Cloudflare, Resend) and the secrets broker. One tapped
  third-party skill = unreviewed instructions loaded fleet-wide with exfil paths
  pre-wired; #237 means an agent/subagent reviewer can't be trusted to vet it.

## Revised direction (resolving the open decisions)

The review effectively answers five of the six open decisions:

1. **Source of truth → declarative manifest.** Move the curated lists + pinned
   commits out of the bash script into a machine-readable manifest that both the
   script and kitd read. kitd edits the manifest only (never `~/.agents`
   directly) and invokes the existing idempotent script. `git` is the audit
   trail and rollback. One writer, one apply path.
2. **Add → staged, disabled by default; enable is separate.** Adding stages
   content and never loads it. Enable is a distinct action gated on a
   human-confirmed diff of the literal instruction text, pinned by content hash;
   sources default-deny behind an allowlist. Keep taps for list/disable/remove;
   do not make *enabling unreviewed code* cheaper than the shell.
3. **Connector secrets → by-name only.** Values never enter the UI, kitd memory,
   or the audit log; add-connector routes to the Secrets screen. Audit redaction
   is a tested hard invariant.
4. **Verification → three-valued, cheap by default.** Manifest/parse checks and
   canonical-hash-vs-derived-hash staleness by default; real-spawn load check is
   lazy, one harness at a time, cached with a TTL, as a background job — never a
   billed turn, never 6-way fan-out.
5. **Plugins (e.g. EGM) → read-only.** kitd can't snapshot/rollback another
   harness's plugin store, so show plugin state; don't mutate it.
6. **Rules scope (still author's call):** global `AGENTS.md` editing is the
   highest-risk path; at minimum lint-before-save + dry-run + snapshot.

Transactional apply: snapshot `~/.agents` (it is small — keep it as its own git
repo or a tar), apply to staging, run doctor as a required pre-flight gate,
atomic symlink-swap only when green, restore snapshot on any failure, and defer
removals/rewrites for harnesses with a live session.

**Reopened for the author:** given how much of the write path `git` + the
existing script already cover, should v1 ship **read-only (status + doctor + a
button that runs the existing script and streams output)** and earn the write
path later — or build the **full transactional manager** now per the revised
direction above?
