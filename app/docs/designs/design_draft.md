# Design Draft — Hatch "Agents / Development" view (read-only v1)

- Author: Mike Henken
- Date: 2026-11-23
- Status: Draft, pre-review (EGM egm-draft output). Predecessor: `concepts_brief.md`.
- Conforms to: `feature-spec-standard.md` (problem, goals/non-goals, architecture,
  alternatives, risks).

## Problem statement

The phone's agent layer — shared skills (`~/.agents/skills/`), subagents
(`~/.agents/agents/`), rules (`~/.agents/AGENTS.md`), per-harness MCP connectors,
and now per-harness plugins (EGM) — is the one major subsystem Hatch does not
surface. There is no on-device way to see what is installed, whether each of the
six CLIs actually loads it, or what it costs in per-session context. Verification
is manual (launch a CLI headless, ask it to list skills). This draft specifies a
**read-only** first version: see and diagnose the agent layer, and re-run the
existing install script — no new mutation API.

## Goals

- One screen that shows, per item: what is in the canonical set (skills,
  subagents, rules), which harnesses wire it, and its estimated per-session token
  weight.
- Show MCP connectors per harness with their token weight (the dominant cost).
- Show per-harness plugins (e.g. EGM) as read-only state.
- A **Doctor** with three-valued health (`ok` / `verified-failed` /
  `unverified-stale`) that is cheap by default and never fans out six live spawns.
- A **Sync** action that runs the existing `fold-ubuntu-skills.sh` and streams its
  output — the only state-changing action, and it changes nothing the script
  didn't already own.
- Make context cost legible so the "keep it lean" rule becomes visible, not a vibe.

## Non-goals (v1)

- No add / enable / disable / remove endpoints. No in-app `AGENTS.md` editing.
- No manifest refactor of the install script (that is a prerequisite for a future
  write path, specified later — see Future work).
- No mutation of per-harness plugins (EGM install/enable stays in its runbook).
- No Cursor/OpenCode EGM support (unsupported upstream).
- Not multi-device; single operator; localhost only.

## Proposed architecture

### Components

1. **kitd read endpoints** (new, all `GET` except Sync):
   - `GET /v1/agents/inventory` — the canonical set + per-harness wiring + plugins
     + token weights. Pure filesystem read; no CLI spawn.
   - `GET /v1/agents/doctor?depth=cheap|cached` — per-harness, per-item health with
     a source and timestamp. `cheap` = file/symlink/hash/frontmatter checks only.
     `cached` = last background real-spawn result if present.
   - `POST /v1/agents/sync` — runs `${FOLD7_HUB}/setup/fold-ubuntu-skills.sh`,
     streams stdout/stderr (chunked), returns exit status. Idempotent; this is the
     existing trusted script, invoked, not reimplemented.
   - (Background, optional) a periodic real-spawn load check that writes a cached
     doctor result; never on the request path, never six-way concurrent.
2. **Hatch app**: a new `Screen.Dev` in the existing `AGENTS` nav section (beside
   the current `Sessions` entry), new `Kitd` client data classes + suspend calls,
   one Compose screen with four read sections + Doctor + Sync.

### Data flow

```
AgentsDevScreen ──GET /v1/agents/inventory──▶ kitd ──reads──▶ ~/.agents/*, ~/.claude/skills,
             ──GET /v1/agents/doctor────────▶        ~/.cursor, ~/.codex, ~/.config/opencode,
             ──POST /v1/agents/sync─────────▶        per-harness MCP configs, plugin dirs
                                             ◀──JSON / streamed script output──
```

### What `inventory` reads (ground truth = files on disk)

- Skills: each dir under `~/.agents/skills/`, its `SKILL.md` frontmatter
  (`name`, `description`), byte size of the description → token estimate.
- Subagents: `~/.agents/agents/*.md` frontmatter.
- Rules: `~/.agents/AGENTS.md` (+ `~/.claude/CLAUDE.md` pointer), size.
- Wiring per harness: Claude symlinks in `~/.claude/skills/`; native readers
  (Cursor/OpenCode/Codex/Gemini) resolve `~/.agents` directly; OpenCode generated
  copies in `~/.config/opencode/agents/`.
- Connectors: parse each harness's MCP config (`~/.gemini/settings.json`,
  `~/.cursor/mcp.json`, `~/.codex/config.toml`, `~/.config/opencode/opencode.json`,
  `~/.copilot/mcp-config.json`, `claude mcp list`). Report server name + a token
  weight **estimated from its advertised tool-schema count** (connectors are the
  real sink: one server can ≈150 tool schemas vs a skill's tens). Secret-backed
  servers show the secret **name** only, never a value.
- Plugins: EGM presence per harness (`~/.gemini/config/plugins/egm`,
  `claude plugin list`, `codex plugin list`), read-only.

### Doctor model (three-valued, cheap-first)

Per harness × item: `ok` (reachable + parses + wired), `verified-failed` (missing
symlink, unparsable frontmatter, canonical-hash ≠ OpenCode-copy hash, dead link),
`unverified-stale` (can't be known without a spawn, and no fresh cached result).
Every row carries `source` (`file` / `cached-spawn`) and `checked_at`. A flaky or
timed-out probe is `unverified-stale`, never silently `ok`. Behavior-level issues
that leave no file footprint (e.g. the #237 `AGENTS.md` leak into reviewers) are
explicitly out of Doctor's scope and labelled as such in the UI so green is not
over-read.

### UI (portrait, one-handed)

Stacked sections (not a 6-wide table): **Skills**, **Subagents**, **Rules**,
**Connectors**, each row = name · wired-harness chips · token weight · health dot.
A **Doctor** summary band (counts by state, last-checked, re-check button) and a
**Sync** button that opens a streamed-output sheet. A persistent banner when kitd
is unreachable or a doctor result is stale, so a frozen view is never mistaken for
healthy. Connectors render on their own heavier budget line with a per-harness
context subtotal.

## Alternatives considered (mandatory)

1. **Full transactional write manager now.** Rejected for v1: the goldfish review
   showed the write path is ~90% covered by `git` + the existing script, and
   promoting the kitd token to read+write of executable agent instructions makes
   it a crown-jewel credential (one tapped third-party skill loads fleet-wide into
   agents holding broad connectors + the secrets broker). Deferred until the
   manifest refactor + staged add/enable + content-hash pinning are in place.
2. **Pure CLI/TUI, no app screen.** Rejected: the operator already lives in Hatch
   for the rest of the machine; a separate TUI fragments the control surface and
   still needs the same kitd read endpoints.
3. **Doctor by spawning each CLI on every open.** Rejected: slow and proot-flaky,
   OOM risk fanning out six, and a model round-trip would be billed to verify a
   fact that only changes on mutation. Kept as a cached background job instead.
4. **Reuse the existing `Modules` adopt form for agents.** Rejected: Modules models
   services/databases/agent-CLIs as processes; skills/subagents/rules/connectors
   are config artifacts with different identity, wiring, and health semantics.

## Risks & mitigations

- **False-green Doctor** (file check passes, CLI silently didn't load): mitigated
  by three-valued health + canonical-vs-derived hash checks + a labelled scope
  boundary; real load confirmed only by the cached background spawn.
- **Sync half-applies and bricks CLIs** (idempotent ≠ atomic): v1 only *invokes*
  the existing script, so blast radius is identical to running it in the shell
  today; mitigation is to surface exit status + full output and link the revert
  path (`git` on the hub) rather than claim success. A transactional
  snapshot→stage→swap wrapper is specified as future work, not v1.
- **Token-weight estimates mislead**: label them estimates; derive connector cost
  from advertised schema count, not guesses; show method in the UI.
- **Secret leakage via connectors**: by-name only is a hard invariant; add a unit
  test asserting no connector value or secret appears in any `/v1/agents/*`
  response.
- **Cloud vs device**: this spec and the app build here do not reach the phone
  until committed and pulled; kitd endpoints and the screen run on-device.

## Success measures

- Open the screen and, without touching a shell, correctly see which skills each
  harness loads and which it doesn't (cross-checked once against a manual headless
  list).
- Doctor flags at least one real pre-existing drift (e.g. an OpenCode copy stale
  vs canonical) that was previously invisible.
- The connector context subtotal makes the heaviest MCP server obvious at a glance.

## Implementation plan (v1)

1. kitd: `GET /v1/agents/inventory` (filesystem read + token estimates).
2. kitd: `GET /v1/agents/doctor?depth=cheap` (file/symlink/hash/frontmatter).
3. kitd: `POST /v1/agents/sync` (spawn existing script, stream output).
4. App: `Kitd` data classes + calls; `Screen.Dev` in `AGENTS` section; screen UI.
5. Background cached real-spawn doctor (optional, follow-on within v1).
6. Verification: unit test for secret redaction; manual cross-check of one
   harness's loaded-skill list vs Doctor.

## Future work (explicitly out of v1)

- Manifest source-of-truth refactor (curated lists + pins out of bash into
  machine-readable data both script and kitd read).
- Write path: staged add → human-confirmed content-hash-pinned enable →
  transactional apply with snapshot/rollback; connector add routed through the
  Secrets screen; kitd token scoping/rotation before any write capability ships.
