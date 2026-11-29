# Module author contract

Official modules live in `modules/<id>/` in the core tree. A module you adopt or scaffold lives in the local tree. An update replaces core. It never touches local modules and never touches config. `modules/artex` is the reference module shape. `modules/cloudflare` is the command-schema example.

## Layout

```
modules/<id>/
  module.toml
  defaults.toml
  config.schema.toml
  install
  remove
  doctor
  docs/runbook.md
```

`module.toml` uses schema 1 and a `kit_api` range. `start` and `stop` are required when the module declares services. `update` is optional.

## Commands

Reserved lifecycle names: `install`, `update`, `start`, `stop`, `doctor`, `remove`.

A `[[commands]]` entry points `script` at a file in the module directory. `kind = "lifecycle"` marks a lifecycle command. `kind = "kit"` is an extra command, run with `kit run MODULE NAME`. `modules/cloudflare` declares `doctor` as lifecycle and `status` as `kind = "kit"`. Script names that contain `/` or `..` are rejected.

`inherits` on a command is the subset of the module's inherited settings the script receives. Keys the module owns stay. An empty inherits list means the module's full config.

## Three trees

- Core: the kit binary and official modules. An update replaces this tree.
- Local: adopted and scaffolded modules. An update never touches this tree.
- Config: main settings and per-module feature files. An update never touches this tree.

## Bundles

`bundles/<id>/bundle.toml` names modules in install order. It is not a second runtime. `kit bundle install ID` installs that list and stops at the first failure.

## Adopt

`kit module adopt NAME --kind database|agent|service --bin BIN` wraps a binary already on PATH. It writes a local module. Adopt does not download.
