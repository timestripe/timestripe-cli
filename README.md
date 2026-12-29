<p align="center">
  <img src="assets/logo.svg" alt="Timestripe" width="80" height="80" />
</p>

<h1 align="center">Timestripe CLI</h1>

<p align="center">
  The official command-line client for the <a href="https://timestripe.com">Timestripe</a>.
</p>

<p align="center">
  <a href="https://skills.sh/timestripe/timestripe-cli"><img src="https://skills.sh/b/timestripe/timestripe-cli" alt="skills.sh" /></a>
</p>

---

## Install

### Homebrew (macOS, Linux)

```bash
brew install timestripe/tap/timestripe-cli
```

Upgrade later with:

```bash
brew upgrade timestripe-cli
```

### From source

Requires Go 1.26+.

```bash
go install github.com/timestripe/timestripe-cli/cmd/timestripe@latest
```

Or clone and build:

```bash
git clone https://github.com/timestripe/timestripe-cli
cd timestripe-cli
make build   # → ./bin/timestripe
```

### Pre-built binaries

Download for macOS or Linux (amd64 / arm64) from the [Releases](https://github.com/timestripe/timestripe-cli/releases) page.

## Quick start

```bash
timestripe auth login                  # opens your browser
timestripe spaces list
timestripe boards list --space-id <space-id>

# Parent references accept a name or an ID, so you rarely need to look one up:
timestripe add "Ship the thing" --space Work --bucket "This Week" --horizon week --date friday
timestripe goals list --open
timestripe done "Ship the thing"
```

Every command has `--help` with full flag and subcommand documentation:

```bash
timestripe --help
timestripe goals create --help
```

## Authentication

OAuth authentication with your browser:

`timestripe auth login`

Request the read-only scope (write operations will fail):

`timestripe auth login --read-only`

Skip the browser by using a personal api key (manage keys in [Settings](https://timestripe.com/settings/#api-keys)):

`timestripe auth login --token <your-api-key>`

Or supply a token per-invocation via env, bypassing stored credentials entirely:

`export TIMESTRIPE_TOKEN=<your-api-key> timestripe ...`

Related commands:

- `timestripe auth whoami` — show the authenticated user
- `timestripe auth status` — verify the stored token still works
- `timestripe auth logout` — remove stored credentials


## AI agents

`timestripe` works with any AI agent that can run shell commands — `--json` output is structured, exit codes are stable, and a ready-made skill ships with the repo.

- **Claude Code:** drop [`skills/timestripe/`](skills/timestripe) into `~/.claude/skills/` (global) or `<your-project>/.claude/skills/` (per-project). Claude loads it automatically when you mention goals, tasks, todos, spaces, or Timestripe.
- **Other agents:** point the agent at [`skills/timestripe/SKILL.md`](skills/timestripe/SKILL.md). It documents the command surface, JSON envelope, server-side filters, and common recipes.


## Commands

| Command | Purpose |
| --- | --- |
| `auth` | Log in, log out, inspect the active session |
| `spaces` | Manage spaces |
| `boards` | Manage boards |
| `buckets` | Manage buckets |
| `goals` | Manage goals |
| `comments` | Manage goal comments |
| `events` | Inspect activity events (read-only) |
| `folders` | Manage folders and which goals belong to them |
| `memberships` | Manage workspace memberships |
| `users` | Look up users |
| `config` | Show resolved configuration |
| `version` | Print version, commit, and build date |

Most resource commands expose `list`, `get`, `create`, `update`, and `delete`. `events`, `memberships`, and `users` are read-only: they expose `list` and `get` only. Run `--help` on any command for details.

## Shortcuts

### Quick commands

| Command | Same as |
| --- | --- |
| `timestripe add "Buy milk"` | `timestripe goals create "Buy milk"` |
| `timestripe done <goal>` | `timestripe goals update <id> --checked` |
| `timestripe reopen <goal>` | `timestripe goals update <id> --checked=false` |

`done` and `reopen` accept a goal name as well as an ID.

### Short flags

A letter means the same thing on every command.

| Short | Long | | Short | Long |
| --- | --- | --- | --- | --- |
| `-f` | `--file` | | `-H` | `--horizon` |
| `-n` | `--name` | | `-d` | `--date` |
| `-s` | `--space` | | `-q` | `--search` |
| `-b` | `--bucket` | | `-l` | `--limit` |
| `-a` | `--assignee` | | `-A` | `--all` |

Note that `-s` is always `--space` and `-q` is always `--search`; `-b` is always `--bucket`, never `--board`.

### Names instead of IDs

`--space`, `--bucket`, `--board`, `--goal`, `--folder`, `--parent`, and `--assignee` all accept a name as well as an ID. An ID always wins if a name happens to collide with one. `--assignee` also matches an email address or a full name.

If a name is ambiguous, the CLI lists the candidates. In an interactive terminal it prompts you to pick one; when stdin is a pipe or a file it just returns the error, so scripts never block.

### Dates

`--date` (and `--date-from`, `--date-to`, `--updated-since`) accept:

| Form | Example |
| --- | --- |
| ISO date | `2026-09-01` |
| Relative day | `today`, `tomorrow`, `yesterday` |
| Weekday | `friday`, `next friday`, `last friday` |
| Offset | `+3d`, `-1w`, `+2m`, `+1y` |
| Clear the field | `none` |

A bare weekday means the next one **including today**, so `friday` on a Friday means today. `next friday` is strictly after today.

`--start-time` and `--end-time` are times of day: `09:00`, `9am`, `21:30`, `5:30pm`.

`none` also clears `--horizon`, `--color`, `--bucket`, `--parent`, and `--assignee`.

### Filtering by completion

```bash
timestripe goals list --open      # not done
timestripe goals list --done      # done
```

`--checked` still works, but needs an `=`: `--checked=false`. The bare `--checked false` is rejected rather than silently parsed as `--checked=true`.

### Goals on a board

```bash
timestripe goals list --board-id <board-id>      # across all of the board's buckets
```

### Moving a goal to another space

```bash
timestripe goals update <goal-id> --space Work --bucket none --parent none
```

The goal's bucket, parent, and assignee must be valid in the new space, so replace or clear any that aren't in the same command.

### Attaching files

```bash
timestripe goals attach <goal-id> photo.png notes.pdf      # append to an existing goal
timestripe comments attach <comment-id> a.png b.png
timestripe goals attach <goal-id> - --filename report.pdf < report.pdf      # from stdin
timestripe add "Trip" --space Home --attach photo.png --attach notes.pdf
timestripe comments create "Done, see:" --goal Trip --attach result.png
```

`--attach` works on `create` and `update` for both goals and comments. To choose where a file goes, refer to it by name in the description:

```bash
timestripe add "Trip" --space Home --attach ~/maps/route.png \
  --description 'Route: ![](attachment:route.png) Bring water.'
```

`![](attachment:name.png)` shows an inline PNG, JPEG, or GIF; `[file](attachment:name.pdf)` shows a file card. If a name has spaces or parentheses, use angle brackets: `![](<attachment:my photo (1).png>)`. Files you don't mention go at the end, and file names must be unique within a command. On `update`, `--attach` requires `--description`, which replaces the current one.

### Sharing by link

`--public` on `goals` and `boards` `create` / `update` makes the item viewable by anyone with its URL. `--public=false` makes it private again.

### Shell completion

```bash
timestripe completion zsh > "${fpath[1]}/_timestripe"
```

Enum flags (`--horizon`, `--color`, `--sort`, `--layout`, `--type`) complete their valid values. Invalid values are caught locally, before any network request, with a "did you mean" suggestion.

## Output formats

Pick a format with one of these mutually-exclusive flags:

| Flag | Output |
| --- | --- |
| `--json` | JSON |
| `--yaml` | YAML |
| `--table` | Pretty table (default on a TTY) |
| `--markdown` | Markdown table |
| `--csv` | CSV |

When stdout isn't a TTY, the default switches to JSON, so piping is safe:

```bash
timestripe goals list --json | jq '.items[] | select(.checked == false) | .name'

# or let the server do the filtering
timestripe goals list --open --json | jq '.items[].name'
```

### Selecting fields

`--fields` limits the response to the fields you name, in any output format. In tables and CSV they become the columns, in the order given:

```bash
timestripe goals list --fields id,name,date --csv
timestripe add "Buy milk" --space Home --fields id,url --json
```

It works on every command that returns a resource. Names are the API's `snake_case` ones, and shell completion lists them.

## Pagination

List commands accept:

| Flag | Effect |
| --- | --- |
| `--limit <n>` | Max items returned across all pages |
| `--offset <n>` | Starting offset into the result set |
| `--all` | Fetch every page; ignores `--limit` |

## Configuration

Config and credentials live in `$XDG_CONFIG_HOME/timestripe/` (default `~/.config/timestripe/`).

Environment overrides:

| Variable | Effect |
| --- | --- |
| `TIMESTRIPE_TOKEN` | Bearer token used for all requests; overrides stored credentials. |
| `TIMESTRIPE_BACKEND` | Timestripe site root (default `https://timestripe.com`). Useful for staging or self-hosted environments. |
| `XDG_CONFIG_HOME` | Override the config directory base. |

Inspect what the CLI sees:

```bash
timestripe config show
```

## License

MIT — see [LICENSE](LICENSE).

## Links

- [Timestripe](https://timestripe.com)
- [Issues](https://github.com/timestripe/timestripe-cli/issues)
- [Releases](https://github.com/timestripe/timestripe-cli/releases)
