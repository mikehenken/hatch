# kit

Kit manages a phone dev setup as modules with layered config, a local daemon, and an MCP server for agents. Hatch is the app. Agents reach the daemon through MCP, and the daemon enforces their tier.

```bash
go build -o kit .          # in Termux (go 1.27); `go test ./...`, `go vet ./...`
./kit lint                 # check every module
kit update ~/code/kit      # ship changes to the running core (staged, with rollback)
GOOS=linux GOARCH=arm64 CGO_ENABLED=0 go build -o kit-linux .   # guest build for kit-mcp
```

```bash
go test ./...
go vet ./...
kit lint
```

The hosted GitHub job is a facts-file profile check. It is not One UI and it is not a phone. Real One UI runs only on a self-hosted runner labeled `fold7` (workflow `kit-device.yml`, `workflow_dispatch`).

When the model is `SM-F966U`, `memory.sku_gb` 12 is the install floor. Measured RAM stays about 10.8 GB in `memory.total_gb`. `kit profile check` compares live facts to the device profile.

Cloudflare settings are `cloudflare.account_id`, `cloudflare.zone`, and `cloudflare.team_name` in `features/cloudflare.toml`. The token name `CLOUDFLARE_API_TOKEN` stays in the vault. `modules/cloudflare` provides `cloudflare.account` for Remote MCP, Workers AI, and Access tunnels.

`kit module adopt NAME --kind database|agent|service --bin BIN` wraps a binary already on PATH. It does not download.

`kit bundle install ID` installs the modules listed in `bundles/<id>/bundle.toml`, in that order.

`kit run MODULE COMMAND` runs a module command whose kind is kit.

`kit doc new TITLE [--group G]` writes a Markdown file under the docs path. `kit doc export PATH` copies raw Markdown into the hub export folder.

The module contract is `docs/modules.md`. `modules/artex` is the reference module shape. `modules/cloudflare` is the command-schema example.
