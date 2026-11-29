# artex (kit module)

Runs [BaaRai/ARTEX](https://github.com/BaaRai/ARTEX) v0.6.0 (AGPL-3.0) in the Ubuntu guest.
Upstream tag `v0.6.0`, asset `artex-0.6.0-linux-arm64.zip`.

PostgreSQL 18 runs in Termux (`termux-postgres.sh`), not in the guest. Cluster init under proot stalls. The guest reaches it at `127.0.0.1:5432`. Shared buffers are 16MB. TCP accepts only the `artex` role with the vault password `ARTEX_POSTGRES_PASSWORD`. The Unix socket stays inside Termux.

The UI on `127.0.0.1:8787` is `scope-gate.py`. The binary listens on `127.0.0.1:8797`. An empty `artex.scope_hosts` makes task create and run return HTTP 403. `security.artex` off stops both processes. Authorized targets only. See the hub research note for the CERT-EU and FBI warnings.

This module does not vendor the upstream source. `kit install artex` downloads that release.
If this module is exported in the public kit, ship a notice that the running program is AGPL and
point at the tag above plus any local patches.

Use only against systems you own or that a bug bounty / written authorization covers.
The UI and recording proxy bind to 127.0.0.1. On Android, other apps on the phone can still
open loopback TCP. The admin username is ARTEX. The password is vault `ARTEX_ADMIN_PASSWORD`.
Do not set a public bind address.

Cloud LLM order is Anthropic, then OpenAI, then the vault Gemini key through Google's
OpenAI-compatible endpoint (`gemini-2.5-flash`). Local profile uses Ollama and is not autostarted.

v1 autonomy is `ask` only: worker approvals happen in the ARTEX UI, not as Hatch notifications.

## Penetration testing bundle

`kit bundle install penetration-testing` installs `secrets` and then this module. The bundle adds four things to a stock ARTEX install, all idempotent on every start (disable with `artex.penetration_testing = false`).

1. **Egress that obeys the program.** `egress/fetch.py` is a one-request client that sends `artex.research_ua`, spaces requests by `artex.rate_per_second`, never follows redirects unless asked, and appends one JSON line per request to `/tmp/artex-egress.jsonl`. It uses `curl_cffi` Chrome impersonation when that package is importable, which is what gets past TLS-fingerprint blocks (Reddit) that plain `curl` and the built-in `WebFetch` cannot.
2. **A custom tool named `egress_fetch`.** ARTEX agents can call it directly, or reach the same script through Bash. Prefer the tool: it carries the UA and the rate limit without the model remembering flags.
3. **Bounty settings.** `traffic_capture`, `agent_traffic_binding`, `web_search_enabled` and `llm_record` are set to true. Without the first two, every finding lands `unverified: no proof traffic bound`, which is how a reflection gets promoted to an open redirect.
4. **A seed status in `kit doctor artex`.** `seed ok` means the settings and the tool match what the bundle wants; `seed pending: ...` names what drifted.

Config for the bundle:

| Key | Default | Use |
|---|---|---|
| `artex.research_ua` | empty | Program-required UA, for example `RingResearcher_handle` |
| `artex.rate_per_second` | `1` | Hard ceiling, 1 to 5 |
| `artex.penetration_testing` | `true` | Seed settings and the tool on start |

Programs that name a header (`X-HackerOne-Research: handle`) still need it per request: `egress_fetch` takes a headers object, and Bash callers pass `--header 'X-HackerOne-Research: handle'`.

Known limits: `chromium.launch()` hangs under proot. Headless pages go through `fold7-browser`, which starts Chromium 159 on `127.0.0.1:9223` for `connect_over_cdp`. `curl_cffi` still covers TLS fingerprinting. Solving page challenges is target-specific and belongs in a small wrapper, not in this module.
