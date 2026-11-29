---
title: Cloudflare
description: Account used for Remote MCP, Workers AI, and Access tunnels.
tags: [module]
---

# Cloudflare

Kit uses a Cloudflare account for Remote MCP, Workers AI, and Access tunnels.

Settings live in `features/cloudflare.toml`: `cloudflare.account_id`, `cloudflare.zone`, and `cloudflare.team_name`.

The API token stays in the vault. Its name is `CLOUDFLARE_API_TOKEN`. Doctor prints `missing` and the empty key names. It does not print the token.

`kit run cloudflare status` shows whether the account id and zone are set.
