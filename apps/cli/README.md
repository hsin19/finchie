# cli

Finchie's API as commands, built at every run from the contract the backend serves. The web app is the owner's way into the ledger; this is an AI agent's, for questions about it, analysis, and later work on it such as sorting spending into categories.

## Running it

Nothing to install: [uv](https://docs.astral.sh/uv/) runs it straight from the repository, from its own cache, with a Python of its own.

```sh
uvx --from "git+https://github.com/hsin19/finchie#subdirectory=apps/cli" finchie --help
```

That runs the latest commit on `main`, not a checkout; `task cli:run -- <command>` runs the checkout's code.

## Settings

From `FINCHIE_*` environment variables, which take precedence, or `~/.config/finchie/config.toml` (`$XDG_CONFIG_HOME/finchie/config.toml`).

| Key             | Variable                |                                                                                                                    |
| --------------- | ----------------------- | ------------------------------------------------------------------------------------------------------------------ |
| `url`           | `FINCHIE_URL`           | The backend: the deployment's address, or `http://localhost:8080`                                                  |
| `client_id`     | `FINCHIE_CLIENT_ID`     | The agents' Access service token (below). Leave both out for a backend without Access, such as one running locally |
| `client_secret` | `FINCHIE_CLIENT_SECRET` |                                                                                                                    |

The file holds a secret that reads the whole ledger: `chmod 600` it.

### The agents' service token

The deployment sits behind Cloudflare Access (ADR 0008). Agents get a service token of their own, not the mailbox Worker's; the backend lets it read and upload, nothing else. Set up once:

1. A service token (say `finchie-agents`) that does not expire, let through the Finchie Access application by a Service Auth policy, the mailbox's or one of its own:
   - **By hand**, in Cloudflare Zero Trust: Access, Service credentials, create the token and keep its Client ID and Client Secret; then add it to a Service Auth policy of the Finchie application.
   - **As code**, where the deployment keeps its Cloudflare setup in Terraform or OpenTofu: a `cloudflare_zero_trust_access_service_token` resource, a `non_identity` policy on the application that includes it, and its `client_id` and `client_secret` (sensitive) as outputs to read the values from.
2. The backend: set `BACKEND_ACCESS_AGENT_CLIENT_ID` to the Client ID, which is not a secret.
3. The machine the agent runs on: put `url`, `client_id`, and `client_secret` in the config file. The secret goes nowhere else.

Leaked, the token reads the ledger until it is revoked or its secret rotated.

## For agents

[`.agents/skills/finchie/SKILL.md`](../../.agents/skills/finchie/SKILL.md) is the skill for this CLI; an agent working in this repository finds it by itself. To have it in every project on a machine:

```sh
npx skills add hsin19/finchie --skill finchie -g
```
