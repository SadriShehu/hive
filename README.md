# hive

Track every coding-agent session (Claude Code, opencode, GitHub Copilot CLI, Codex, and Google Antigravity) as one tree:
who spawned whom, what each agent is doing right now, and a key press to jump into
or command any of them. Each agent runs its own real TUI in a tmux window; hive never
wraps or reimplements an agent.

How it works, and why: [DESIGN.md](DESIGN.md).

## Demo

![hive showing a team and Claude Code, opencode, Codex and Copilot CLI sessions as one tree: the team's board and channel, previewing an agent, messaging and jumping into one, and starting a child agent from the popup](docs/demo.gif)

A Claude session spawns an opencode agent, which runs a headless Codex exec; all
three show up as one tree, next to a small team whose members work on the same
checkout. From there: watch each pane live, open the team's board and channel to read
the posts and write back, send an agent a message, jump into it, or start a child of
your own.

The agents and team members in the demo are scripted stand-ins that report to hive the
way the real tools do, so recording it spends nothing; `docs/demo/record.sh` records it
again (it needs [vhs](https://github.com/charmbracelet/vhs)).

```sh
hive                 # the tree, in the current pane or a `hive` tmux session
```

With the keys bound (`hive install tmux`), **prefix + a** opens the tree over whatever
you're doing and closes once you jump somewhere, and **prefix + A** jumps straight to the
agent that needs you.

## Quick start

hive needs tmux, on macOS or Linux.

```sh
brew install SadriShehu/tap/hive    # or: go install github.com/sadrishehu/hive@latest
hive install                        # hooks for every agent it finds, and the tmux keys
hive                                # the tree
```

Every agent you start from then on shows up in the tree, however it was started: by
you, by another agent, or with `n` in the tree. Past sessions are imported too. `hive new
auto`, or tool `auto` in the tree's form, [picks the model](#picking-the-model-auto), and
the tool, for the prompt.

## Your first five minutes

1. See the change before you trust it: `hive install --dry-run` prints a unified diff of
   every file hive would edit, then `hive install` makes it (with backups).
2. `hive` opens the tree, or **prefix + a** does when you are inside tmux.
3. Press `n`, type a prompt and press `↵`: the agent starts in its own tmux window, and the
   right side of the tree shows its screen live.
4. Press `↵` on a row to jump into that agent's pane.
5. Come back with **prefix + a**. A `◆` marks an agent that needs you;
   **prefix + A** jumps straight to the one that has waited longest.

## Install

```sh
brew install SadriShehu/tap/hive               # macOS, with Homebrew
go install github.com/sadrishehu/hive@latest   # any OS with Go; or `go install .` in a checkout
hive install                                   # connect every agent found on PATH
```

`brew upgrade` brings hive along with everything else; for hive alone it is
`brew upgrade --cask hive`, because the plain name `hive` is Apache Hive in homebrew/core.

Prebuilt binaries for macOS and Linux are on the
[releases page](https://github.com/SadriShehu/hive/releases). `hive --version` shows
which build you run.

`hive install` adds hooks to `~/.claude/settings.json` (backed up to
`settings.json.bak-hive`), writes `~/.config/opencode/plugin/hive.js`, adds
`~/.copilot/hooks/hive.json` for Copilot CLI (or `$COPILOT_HOME/hooks/hive.json`,
backed up to `hive.json.bak-hive` when an existing file is changed), adds hooks
to `~/.codex/hooks.json` for Codex (or `$CODEX_HOME/hooks.json`, backed up to
`hooks.json.bak-hive`), and adds a `hive` hook to `~/.gemini/config/hooks.json`
for Google Antigravity (or `$ANTIGRAVITY_GEMINI_DIR/config/hooks.json`, backed up
to `hooks.json.bak-hive`). Antigravity's hooks cover its CLI (`agy`), app and IDE;
`hive install antigravity` installs them when `agy` isn't on PATH but the app or
IDE is. Codex asks you to trust the new hooks when it next starts.
It is safe to rerun, and `hive install --dry-run` shows a unified diff of every file it
would change without changing anything; `hive uninstall --dry-run` does the same for
removal. `hive uninstall` removes exactly what it added. Hooks load when
an agent starts, so running sessions pick them up after a restart; until then they
show as untracked, or are adopted as soon as they spawn another agent.

## The tree

Run `hive`. Inside tmux it opens in the current pane; outside tmux it attaches to a
tmux session called `hive`, with the tree in its first window. With the popup key
bound (`hive install tmux`), **prefix + a** opens the tree over whatever you're doing
and closes once you jump somewhere. Running `hive install tmux` again picks up the
popup's new size. The header counts the agents that need you. While a tool found on
PATH isn't connected, or tmux has no popup key, it also says `⚠ not connected: claude,
codex · run hive install`; hive checks at start and on each 30s sync.

```
 hive  ● 3 live  ·  203 sessions                                           last 24h
▾ ● claude   Admin phase 2                          2m │ claude Admin phase 2
├─   ● opencode admin-phase2-backend           run   1m │ ● working · interactive · pane %1 · ↵ jumps there
│  └─   ● opencode explore handlers            sub   1m │ ~/go/src/…/kudoesim
└─   ○ claude   lint fix                        run  30m │ ────────────────────────────────
                                                        │ › implement the backend plan
                                                        │   ⚙ Bash: go test ./...
                                                        │ All gates green.
```

The right side is live: the screen of the session's tmux pane, or the end of its
transcript for a headless run, a subagent or a finished session.

| Key | Does |
| --- | --- |
| `↵` | jump to the session's pane (a subagent: its parent's); reopen it if it isn't running |
| `s` | send a message: typed into its pane, or reopens it with the message |
| `n` / `c` | start an agent / start one as a child of the selected session; tool or model `auto` picks for the prompt |
| `r` | reopen a finished session in its tool's own TUI |
| `x` | stop it (asks first); a window hive opened closes with it |
| `d` | move it and everything under it to the trash (asks first) |
| `t` | the trash: `r` restores, `d` deletes for good, from its tool too (asks first) |
| `/` | filter by title, folder or ID, across all history; `team:<name or ID>` shows a team's subtree, a bare `team:` every team |
| `a` · `i` · `←/→` | all history or last 24h · hide subagents · fold |
| `y` · `S` · `tab` · `?` | copy ID · sync now · hide preview · help |
| `u` · `D` | show / hide what the session used (model, tokens, price, context, tools, skills) · show / hide what it changed: files, a diff, and `v` for the full diff in a popup |

`?` opens the help on the keys for where you are: the tree, a team row, the trash, or
the board; the other sections follow in a fixed order. Its key column fits the longest
key and descriptions wrap under it with a hanging indent, so nothing is cut at any
width. `↑`/`↓` (or `j`/`k`), `pgup`/`pgdn` (or `ctrl+u`/`ctrl+d`) and `g`/`G` scroll it,
with a line count on the hint when it doesn't all fit; `esc`, `q`, `?` and `↵` close it,
and other keys do nothing.

A filter says why a row matched: the matched part of a title is in accent, and a row
found only by its folder or ID gets a dim `folder` or `id` tag. An empty result names
the query, and the header reads `matching “…” · all history`.

New agents open in a window of the current tmux session running the tool's real TUI,
linked under the selected session for `c`. The form asks for the tool, the model, the
folder and a first prompt. It opens on the prompt, where most launches start: `tab` and
`shift+tab` move between fields, `←`/`→` picks the tool or model, `tab` completes the
folder and `↵` starts. The model is the tool's own default unless you pick one of
the models it runs, or `auto`, which picks one for the prompt; tool `auto` picks the
tool too, or only the model inside one tool, as the form's mode says. Claude and
Copilot CLI are given their session IDs up front, so they are in the tree at once;
opencode shows as a new session until its first message, Codex reports in as soon
as its TUI starts a thread, and Antigravity reports in when its conversation starts.

## When an agent needs you

An agent needs you when it stops for a permission prompt or asks you a question (Claude
Code, opencode and Codex say so; Antigravity says so when its `ask_question` tool runs;
Copilot CLI has no hook for it). hive lets you know without the tree open:

- **A message in tmux**, on every client not already looking at that agent:
  `hive: claude ‹Admin phase 2› needs you · prefix A jumps there`.
- **prefix + A** goes to the agent that has needed you longest; press it again there
  for the next one. `hive jump --next` does the same from a shell.
- **A count in tmux's status line**, if you add it: `◆2 ●3 ◉1` for 2 that need you, 3
  working and 1 idle (nothing when no agent runs). `hive install tmux` prints the lines
  to add, with your current right side in them. With tmux's default right side:

  ```tmux
  set -g status-right-length 60
  set -g status-right '#{?window_bigger,[#{window_offset_x}#,#{window_offset_y}] ,}"#{=21:pane_title}" %H:%M %d-%b-%y #(hive status --tmux)'
  ```

  If you set `status-right` yourself, add `#(hive status --tmux)` to your own value.
  Avoid `set -ag`, which adds another copy each time tmux.conf is loaded. tmux runs the
  count every `status-interval` (15s unless set).

  Claude Code sends its rate limits only to its status line. If you already have one
  (say `~/.claude/statusline.py`), set `statusLine.command` to
  `hive status --then ~/.claude/statusline.py`: hive records the limits for the team
  channel, then runs your command with the same JSON and prints its line as before.
  hive doesn't edit your settings.
- **A desktop notification**, if you ask for one in the config file:

  ```toml
  # ~/.config/hive/config.toml
  [alerts]
  desktop = true   # osascript on macOS, notify-send on Linux
  tmux    = false  # to turn the tmux message off
  ```

- **A command**, to reach a phone or a chat with no daemon: any program on your
  PATH, run detached with the text, hive's title, the session ID and its folder
  filled in. It runs without a shell, so each element is one argument and nothing
  needs quoting. An [ntfy](https://ntfy.sh) push, for example:

  ```toml
  [alerts]
  command = ["ntfy", "pub", "my-topic", "{text}"]
  ```

  `{text}` is `claude ‹Admin phase 2› needs you`; `{title}` is `hive`; `{id}` and
  `{cwd}` are the session's ID and folder. A failure goes to hive's log, like the
  other alerts.

## From a phone or tablet

`hive serve` shows hive in a browser: the tree with live status, each agent's screen and
transcript, a message box, a bar of single keys for permission prompts, stop and reopen,
and each team's channel and board. It is optional. Nothing else in hive needs it.

**Whoever reaches it can type into your agents, which is a shell on your machine.** So it
listens on `127.0.0.1` only, lets in only browsers you paired, and is meant to be reached
through [Tailscale Serve](https://tailscale.com/docs/features/tailscale-serve), which gives
it an HTTPS name that only your tailnet can open. Don't put it behind a public tunnel.

```bash
hive serve start       # runs in window hive-serve of the hive tmux session
hive serve status      # where it runs, and whether it is older than this hive
hive serve pair        # a link and a code: they let one browser in, once, within 5 minutes
hive serve devices     # the browsers that are paired
hive serve revoke <device>
hive serve stop
```

`hive serve` alone runs it in your terminal until Ctrl+C. On the machine itself, open
`http://127.0.0.1:7878` and pair with the link `hive serve pair` prints. At that address,
keep at most two windows showing an agent in view: a third uses up the connections Chrome
allows, and buttons stop answering until you hide one.

**For a phone:**

1. Install Tailscale on the machine and on the phone, in one tailnet. In the admin
   console, turn on HTTPS certificates and Serve.
2. On the machine: `tailscale serve --bg 7878`. It prints the name, like
   `https://mac.your-tailnet.ts.net`. That name appears in public certificate logs; the
   service behind it does not open from outside the tailnet. Use this form, which proxies
   HTTP: with `--tcp` or `--tls-terminated-tcp`, Tailscale passes the bytes on unread, and
   any device on the tailnet could then claim your login.
3. Start hive with that name and your Tailscale login, once; both are remembered:

   ```bash
   hive serve start --host mac.your-tailnet.ts.net --login you@example.com
   ```

4. `hive serve pair`, and open the link on the phone. The pair page also takes the code
   by hand, which an app on the Home Screen may need, as it can keep its cookies apart
   from Safari's.

A paired browser stays paired for 90 days; then the server forgets it, and it pairs again. Safari can end it sooner: it
clears what a page stored for a site you haven't touched in seven days of use, and hive
keeps half of the pairing there, so a browser you left alone for a week may ask to pair
again. If a phone is lost, run `hive serve revoke` and remove it from the tailnet.

**What you can do.** Read everything; send a message (an ended session reopens with it);
press `Enter`, `Esc`, the arrows, `Tab`, digits, `y`, `n` or `Ctrl+C` in an agent's pane;
stop and reopen; write to a team or to one member. When an agent waits on a numbered
question, its answers are buttons with their words, above the keys. A key goes out only if the screen is still the one you
saw: when it changed, the page shows the new screen and asks again, with "send anyway" to
press it all the same. `Esc` and `Ctrl+C` always go out, since they interrupt an agent
whose screen changes every second. Starting agents,
editing the board and the trash still need the terminal, and deleting for good always will.

**Phone, tablet, desktop.** A phone shows the list or one agent at a time, upright or on its
side. A tablet shows both, and `⇤` gives an agent's screen the whole width. With a keyboard,
`Ctrl+Enter` or `Cmd+Enter` sends. To open hive like an app, use Share → Add to Home Screen
in Safari, or Install in Chrome.

**Alerts.** The open page shows who needs you. For an alert while it is closed, `[alerts]
command` (above) can call a push service such as ntfy with a link to
`https://<name>/#/s/{id}`; that service then sees the session's title, so use a long random
topic or host it yourself.

**Check before the first use from outside your machine** (none of this could be tested
without the phone):

- the page loads over the Tailscale name, pairs, and the live updates keep arriving
  (that Tailscale Serve doesn't hold the event stream back);
- a request through Tailscale is refused without your login: pair from a second tailnet
  user, or leave `--login` off and on to see the difference;
- which `Host` Tailscale Serve hands to hive: if the page says the address isn't one hive
  answers to, pass that name with `--host`;
- the message box stays above the keyboard, and nothing sits under the notch, upright and
  on its side (tested in Chrome with the sizes of an iPhone and an iPad, not on one);
- the Home Screen app stays paired after it is added, and still is after a week without use;
- a link opened from another app lands in the app, not on the pair page.

## Backup Claude accounts

When a Claude Code session stops at the usage limit of its account, hive can reopen it
with another account. This is off until you add an account, and it is for Claude Code
only. A backup account is a second Claude Code folder with its own login.

1. Name the account and its folder in the config file:

   ```toml
   # ~/.config/hive/config.toml
   [[account]]
   tool       = "claude"
   name       = "backup"
   config_dir = "~/.claude-backup"
   ```

2. `hive account setup backup` makes the folder and links the sessions, settings, hooks,
   skills and plugins of `~/.claude` into it. It is safe to run again, and it leaves alone
   what the folder already has of its own.
3. Log in once: run `CLAUDE_CONFIG_DIR=~/.claude-backup claude`, then `/login` with the
   other account, then leave.
4. `hive account ls` lists the accounts and says whether each one is ready.

The account named `default` is the login Claude Code already has. Accounts are tried in
order: `default`, then each `[[account]]` as config.toml lists them.

- **At the limit.** Claude Code tells hive that a turn failed (`StopFailure`, with
  `rate_limit` and a "You've hit your … limit" message). hive records that the account is
  at its limit, stops that session, and reopens it in a new tmux window with the next
  account and a message to continue. The session keeps its ID, its transcript, its place
  in the tree and its team role. Each session moves when it reaches the limit itself, so
  a session in the middle of a turn is never stopped.
- **New and reopened sessions** start with the first account that is not at its limit.
- **How long.** An account stays at its limit until the reset its status line last
  reported for the full window, or 5 hours when hive has no report. Then `default` is
  first again. `hive account reset <name>` forgets a limit at once.
- **Every account at its limit.** hive leaves the session where it is and posts a note to
  its team channel.
- **By hand.** `hive account switch <id> --to <name>` moves one session now. Use it if
  Claude Code shows its limit message and the session does not move: hive logs each
  failed turn (`turn failed:` in the log, `error` and the start of the message), which
  shows what Claude Code sent.
- **What hive can't move.** A headless run, a session outside tmux, and a subagent (it
  uses the account of its parent).

How it works: the window of a moved session gets `CLAUDE_CONFIG_DIR` set to the folder of
the account. The folder shares `projects` (the transcripts) with `~/.claude` through a
link, so `claude --resume` finds the session, and it shares `settings.json`, so hive's
hooks and your own still run. The login is not shared: that is what makes the folder
another account.

Claude Code asks before it continues a session with another account. hive turns that
question off (`CLAUDE_CODE_DISABLE_ACCOUNT_DIALOG=1`) for the sessions it reopens while
an `[[account]]` exists, so that a moved session continues by itself.

What the folder does not share is what Claude Code keeps in its `.claude.json`: the MCP
servers you added for yourself, and which project folders you trust. Claude Code can ask
again whether it trusts a folder the first time the backup account opens it, and the
session waits for your answer.

## Use from the shell

```sh
hive ls           # trees with anything running or active in the last 24h
hive ls --all     # every session ever recorded
hive ls --live    # only running sessions and their ancestors
hive ls --json    # flat list in tree order, for scripts and agents
hive sync         # import history now (hive ls does this on its own); --full re-reads all
```

```
⬡ hive-review   we want to improve hive…         3 members · 2/6 tasks
├─ ● claude     uiux · #2 TUI UX audit          working    0s  ~$1.48  ~/go/src/…/hive    claude:1043899d
└─ ◉ claude     lead · Hive team review         idle      22s  ~$0.90  ~/go/src/…/hive    claude:0332aec3
● claude        Admin phase 2                     working    2m          ~/go/src/…/kudoesim   claude:48873400
├─ ● opencode   admin-phase2-backend         run  working    1m          …/kudoesim/backend    opencode:ses_f18cd743
│  └─ ◉ claude  lint-fix                     run  idle       1m          …/kudoesim/backend    claude:0d683b5d
└─ ○ opencode   admin-phase2-app             run  exited    40m          …/kudoesim/admin      opencode:ses_9a41b2c7
```

● working · ◆ needs you · ◉ idle · ◌ running or untracked · ○ exited.
A team is a `⬡` node with its members under it, each shown by its role and the task
it holds; a done team folds to one dim line unless `--all`. Sessions that aren't on a
team follow the teams. `run` marks a headless session, `sub` a tool's own subagent.
Sessions a tool starts ahead of use (Claude's daemon keeps spares ready for
`claude --bg`) stay hidden until their first message, and the daemon's own processes
are never taken for sessions.

Every action in the tree is also a command, so an agent can start interactive
children, talk to them and check on them. `hive --help` groups them: Start here,
Sessions, Teams, Housekeeping, and For tmux and hooks.

```sh
hive new opencode -p "port the tests" --wait   # start it in its own tmux window; prints its ID
hive new auto -p "fix the flaky sync test"     # pick the tool and the model for the prompt, then start
hive new claude --model auto -p "…"            # pick only the model, inside claude
hive wait <id>                                 # until it has answered: prints "<id> idle", "attention" or "exited"
hive send <id> "now run them"                  # type into it; an ended one reopens with the message
hive keys <id> 2 Enter                         # press single keys, to answer a permission prompt
hive tail <id> -n 20                           # the end of its transcript (--json for agents)
hive usage <id>                                # model, tokens, price, tools, skills, context (--json)
hive diff <id>                                 # what it changed, through your pager (--stat, --json)
hive models                                    # what each tool can run, with the ratings auto picks by
hive jump <id>                                 # go to its pane, reopening it if it has ended
hive jump --next                               # go to the agent that needs you
hive status                                    # one line: how many need you, work, are idle
hive resume <id> -p "carry on"                 # reopen an ended session in the background
hive kill <id>                                 # stop it; a window hive opened closes with it
hive rm <id>                                   # move it and everything under it to the trash
hive trash                                     # list the trash; then `restore <id>`, or `purge <id>` for good
hive doctor                                    # check tmux, the database and every agent's hooks
```

An `<id>` is the full ID (`claude:48873400-…`), the tool's own ID, or any unique
prefix of either. hive prints a short form: the tool, then the shortest prefix of its
ID that no other session of that tool shares, at least eight characters (not counting
a leading `ses_`, so opencode keeps `ses_` plus eight), like git's short hashes. It is
still a prefix, so every command accepts it. `hive new` starts in the
current folder (`--cwd` to change it), in
the background (`--focus` to switch to it), linked under the agent running the command
(`--parent none` or `--parent <id>` to change that), with the tool's default model
(`--model <name>` to set one: the tool's ID or a name for it, like `opus 5.5`, which
`hive models <tool>` lists; `--model auto` to pick one). `--wait` returns once the agent has
reported in, so a `hive send` right after it isn't typed before the agent can read it.
A tool that starts its session only with its first message (opencode without `-p`)
gets a stand-in ID, `opencode:pid-N`, which the other commands accept and which
names the session once it starts.

### Shell completion

hive completes session IDs, teams, roles, task numbers, tools and models as you
type. Install it once for your shell:

```sh
hive completion zsh > "${fpath[1]}/_hive"
hive completion bash > /etc/bash_completion.d/hive
hive completion fish > ~/.config/fish/completions/hive.fish
```

`hive send <TAB>` lists the live sessions first, each with its tool, role, task
and state, as `claude:1043899d  claude · lead · #4 handlers · working`.
`hive team task done <TAB>` lists the tasks it can close, and
`hive team new api --member "backend=claude:<TAB>"` lists claude's models.
Completion opens the database read-only, makes nothing, and calls neither tmux
nor the network.

`hive wait <id>...` returns once each agent is done with what it was given: its turn
is over (idle), it stopped to ask you (attention), or it ended (exited). A message hive
gave it (`new -p`, `send`, `resume -p`) counts only once the agent has answered it, so
a `wait` straight after a `send` waits for the reply, not the turn before it. It prints
each session as it gets there; `--any` returns at the first, and `--timeout` gives up
(exit 1). A fan-out from inside an agent:

```sh
a=$(hive new claude -p "review the API" --wait)
b=$(hive new codex -p "review the UI" --wait)
hive wait "$a" "$b" && hive tail "$a" -n 5 && hive tail "$b" -n 5
```

An agent's shell tool may stop a long command (Claude Code's does after 2 minutes by
default), so a long wait wants a `--timeout` under that limit in a loop, or the
background.

### Deleting

Deleting goes in two steps. `d` in the tree, or `hive rm`, moves a session and every
session under it to the trash, once they have all ended: they leave the tree, history
imports leave them there, and each tool keeps its own copy. From the trash (`t` in the
tree, `hive trash`) a session comes back with everything under it, or is deleted for
good: from its tool, the way the tool deletes a session itself, and then from hive. That
can't be undone, so it asks first; with no terminal to ask on, `hive trash purge` needs
`--yes`, and `--all` empties the trash. A session in the trash comes back on its own if
its agent reports in again.

| Tool | Deleting for good removes |
| --- | --- |
| Claude Code | a background session through `claude rm` (which refuses while its worktree has unpushed work); then the transcript, its folder (subagents, tool output), and the session's `file-history`, `session-env` and `tasks`. The prompt history all sessions share (`history.jsonl`) keeps its lines |
| opencode | the session and its messages, through `opencode session delete` |
| Copilot CLI | its `session-state` folder, as Copilot's own delete does, and its rows in `session-store.db` (turns, files, search index, usage), which Copilot's delete leaves |
| Codex | the rollout and the thread's row in the state database, through `codex delete` |
| Antigravity | its `brain/<id>` folder, conversation database or `.pb`, annotation, pre-compact backups, and its rows in `conversation_summaries.db` (the search index included) |
| a tool from config | only hive's record |

## What a session used

hive reads each tool's own records for the model, the token counts, the price, the tools
and skills called, and how much of the context window is in use. `hive usage <id>`
prints it, `hive ls --json` carries it per row, and `hive ls` adds a `$` column and a
footer total when it has a price. `hive sync` reads what changed since the last sync,
a few KB for a running session.

```
model     claude-fable-5-1 · xhigh
requests  88
tokens    in 2312 · out 215708 · cache read 22468435 · cache write 767681
cost      $43.83 reported by claude
context   477989 of 1000000 (47%)
tools     Bash 41 · Read 22 · Edit 9 · Agent 3
skills    pr-comments 2 · /review 1
```

Where the numbers come from, per tool:

- **Claude Code** writes its exact cost into the transcript when the process exits. While
  a session runs, hive estimates the price from the token counts with built-in list prices
  for Claude models (marked `~`), and Claude's figure replaces it at exit. That figure covers
  the session's subagents and helper calls, so the subagents' own estimates never add to
  it. The context window is 200k, or 1M when the model is set with `[1m]` or a larger
  context was observed.
- **opencode** records the price and tokens per message; hive sums them.
- **Codex** records tokens and the context window, but no price. Add a `[[model]]` with
  prices to `config.toml` to see one.
- **Copilot CLI** records output tokens per message and the full totals, with premium
  requests, when a session ends; until then its numbers are marked partial.
- **Antigravity** keeps its readable transcript without token counts, so hive shows no
  usage for it; its conversation database is protobuf and not read for usage.

```toml
# ~/.config/hive/config.toml
[[model]]                   # USD per million tokens; a built-in row with the same name takes these prices
name           = "gpt-6-luna"
input          = 1.25
output         = 10
cache_read     = 0.125
cache_write    = 1.5
cache_write_1h = 2.5        # optional; cache_write applies to every write without it
context_window = 258400
tier           = "strong"   # how `hive new auto` rates it; see "Picking the model"
```

A `[[model]]` named like a row hive ships with replaces that row's prices and context
window; without prices, it takes the price away. A tier or a rating it doesn't set stays
the built-in one. A name can also cover a family: `gpt-6` prices every `gpt-6-…` model
that has no price of its own.

## What a session changed

`hive diff <id>` shows what a session changed, through git and your own pager, so
`delta`, `diff-so-fancy` or `less` work as they do. For a member of a worktrees team it
is the commits on `hive/<team>/<role>` since the team's base, then what is left
uncommitted in its worktree; for any other session, the uncommitted changes in its
folder. `--stat` prints the summary and file list instead of the diff, and `--json` the
label, base, branch, files and counts. In the tree, `D` shows the same in the preview
(`v` opens the full diff in a popup), and `D` again goes back. A plain folder shared
with live sessions says so, so its changes aren't mistaken for one session's.

## Teams

A team is a few agents working on one goal in one folder, and a channel where they report
to you. Each member is a real session in its own tmux window, as everything hive starts is;
hive keeps the goal, the task board, who is on the team, the channel and the messages
between members.

```sh
hive team new api-v2 --goal "add the admin API: list, invite and remove users" \
    --lead claude --member backend=claude:auto --member frontend=codex --member reviewer=opencode
```

A member is `role=tool` (the tool's default model) or `role=tool:model`, where the model is
the tool's ID (`claude-opus-5-5`), a name for it (`"opus 5.5"`) or `auto`. hive turns a name
into the ID, and refuses a model the tool doesn't run before anything starts, listing the
ones it does; `hive models <tool>` lists them too.

`--part role=text` gives a member its part of the brief, which the lead sees and builds its
tasks around; it wins over a template's `prompt`, and a role that isn't on the team is
refused before anything starts:

```sh
hive team new api-v2 --goal "add the admin API" --lead claude \
    --member backend=claude --member frontend=codex \
    --part backend="own the API handlers" --part frontend="own the web UI"
```

Save that roster as a template in `~/.config/hive/config.toml` and start the next team
with `--from`. The template gives the defaults; a flag you also pass wins, and `--member`
adds to the template's members:

```toml
[[team]]
name      = "api"          # looked up by --from
goal      = "add the admin API"
lead      = "claude"       # a tool[:model], or "none"
cwd       = "~/src/app"    # optional; default: where you run the command
worktrees = true

[[team.member]]
role   = "backend"
tool   = "claude"
model  = "auto"
prompt = "handlers"

[[team.member]]
role = "frontend"
tool = "codex"
```

```sh
hive team new admin-api --from api
hive team save admin-api --as api   # add this team as a template, for next time
```

`hive team save <team> [--as <name>]` appends one `[[team]]` table to `config.toml` with the
team's goal, lead, folder, worktrees and members; `--as` names it, the team's name by
default. It only appends, refuses a name already there, and leaves a config it can't parse
alone.

The team folder is stored as an absolute path, so a relative `cwd` or `--cwd` resolves
where you run the command.

Press `T` in the tree for the same in a form: one row per member (role, tool, model and
its part of the brief; in the model cell `←/→` picks default, auto or one of the models the
row's tool runs, or type a name), with `+` to add a row and `ctrl+d` to remove the focused one, a
template row to fill it from config.toml, and a work row for the shared folder or a
worktree per member. The team is a node in the tree with its members under it, each
titled by the task it holds; select it and the preview is the board and the channel.
`↵` opens the channel full screen with a live line: type to write to everyone (`@role`
for one), `↵` sends, `esc` goes back to the tree, `ctrl+g` reads the whole goal, and the
prompt wraps: `↑/↓` move the caret once you have typed, and `pgup`/`pgdn` (or
`ctrl+u`/`ctrl+d`) scroll the feed. On a narrow screen the live line's placeholder drops
whole segments, and a long team name drops `(@role for one)` first; a wrapped post
continues six columns in, under the name. Each
member's row shows its state, model and effort, short session ID and how full its context
is; the account's rate-limit windows (`5h 7% · resets 4h54m · 7d 22%`) show once per tool,
when the tool reports them. Claude Code sends them only to its status line: point that
command at `hive status --then <your status line>` to keep your line and let hive record
them.

```
⬡ api-v2 · add the admin API: list, invite and remove users
4 members · led by lead · ~/src/app · started 25m ago
● lead · working · claude-opus-5-5 high · context 188k/1M 19% · a1b2c3d4 · plan the API
◉ backend · idle · claude-sonnet-5-5 · context 42k/200k 21% · e5f6a7b8 · the handlers
◆ frontend · needs you · codex-gpt-6-luna · the table view
claude 5h 7% · resets 4h54m · 7d 22%
──────────────────────────────────────────────────────────────
✓ #1 schema for admin users                            backend
● #2 handlers for /admin/users                         backend
○ #3 admin table view                        after #2  frontend
──────────────────────────────────────────────────────────────
10:02 you → lead         start with the schema
10:09 hive → lead        #1 done by backend: users.role added · ready: #2 (backend)
10:21 backend → frontend the list endpoint is GET /admin/users?page=
10:26 hive               frontend needs you
▸ frontend waits on you · its row's ↵ jumps there
```

The lead turns the goal into tasks, each with an owner and the tasks it waits for:
`hive team task add "admin table view" --owner frontend --after 2`. Members claim a task,
mark it done with a note on what changed, or blocked with why. hive posts each, to the
lead when an agent leads, and tells the owner of a task as soon as everything it waits for
is done, so nobody polls.

Press `e` on a team or any of its members to open its board full screen: `j`/`k` (or the
arrows) move, `n` adds a task, `e`/`↵` edits the selected one, `d` marks it done with an
optional note, `b` marks it
blocked and asks why, and `esc` goes back to the tree, or from a form back to the board.
The form takes a title, an optional body, an owner role and the tasks it waits for (`1,2`).
An edit can't make a task wait on itself through a cycle, and clearing the owner of a
claimed task reopens it. The selected task's body and note are shown under the list.
`?` shows the board's keys, with esc going back to the board.

Members post progress with `hive team post`; hive adds its own posts (a member started,
needs you, stopped); you answer with `s`, or on the channel's live line. A message to a
member is typed into its pane when it is idle. If it is working, it waits for its turn to
end; if it is waiting on you, it waits until you answer and the member next goes idle, so a
message never answers a permission prompt. A plain post goes to the channel only; it
reaches a pane only when it names a teammate with `@role`. Every delivered line starts with
`[team · from role]`, so it can't run a slash command in the member's TUI, and holds no
control characters, so it can't reach the TUI as keys. A message delivered more than a
minute after it was written says how old it is there: `[team · from role · 6m ago]`. hive
also strips control characters from team text it draws in the board, the channel and the
tree, so a teammate can't paint your terminal.

| Key, on a team | Does |
| --- | --- |
| `↵` | open the team's channel full screen; on a member row, jump to that member |
| `e` | open the board editor (on a team or any of its members): `n` adds, `e`/`↵` edits, `d` done, `b` blocked, `esc` back |
| `ctrl+g` | read the whole goal and every member's part (a `^g goal` on the title says when it is cut) |
| `s` | message everyone (`@role` for one); on a member, message that member |
| `D` | on a member: show / hide its changes, the commits on its branch and its uncommitted files; `v` opens the full diff |
| `p` | pause or resume: no mail is delivered and no task claimed while paused |
| `L` | take the lead yourself, or hand it back to an agent |
| `x` | stop every member (asks first) |
| `d` · `t` | move the team and its members to the trash (asks first) · show the trash |
| `m` · `T` | hide hive's own posts · start a team |

| Command | Does |
| --- | --- |
| `hive team new <name> [--from template] [--goal text] [--lead tool\|self\|none] [--member role=tool[:model]]... [--part role=text]... [--worktrees] [--cwd folder] [--wait]` | start the team and print the roster; `--from` takes the defaults from config.toml; `--part` gives a member its part of the brief; `--wait` waits for each member's session ID, and a relative `--cwd` is stored absolute |
| `hive team ls` · `board [team] [--tasks] [--channel]` · `log [team]` | the teams, with tasks done · goal, members, tasks, latest posts and each worktree's branch line, with each task's note and body cut to one line at the terminal width (`--tasks` or `--channel` prints just that part, and both print both sections without the goal and roster) · the channel (all take `--json`; with `--tasks` or `--channel`, `--json` keeps only that key) |
| `hive team report [team] [--out path]` | Markdown hand-off: the goal whole, members with state and cost, every task with its note or blocked reason, and the members' posts; `--out team` writes `$HIVE_TEAM_DIR/report.md` |
| `hive team save <team> [--as name]` | append the team as a `[[team]]` template in config.toml, for `hive team new --from`; only appends, and refuses a name already there |
| `hive team post "text"` · `say <role\|all> "text"` | post to the channel · message a teammate; `say --private` keeps it out of the feed (board, log and the tree), while `inbox` still reads it |
| `hive team task add <title> [--body text\|-] [--owner role] [--after n,…]` · `add --file plan.toml [--dry-run]` | add a task and print one line: `#4 added for manager · told now`, `· told when it is idle (working now)` or `· waits for #1 #2`; its owner hears from hive when it is ready. `--file` adds a whole plan of `[[task]]` tables in one call, checking all of it first |
| `hive team task claim <n> [--force]` · `done <n> [--note text]` · `block <n> --why text` · `edit <n> [--title t] [--body b\|-] [--owner role] [--after n,…]` · `reopen <n> --why text` · `ls [n] [--json]` | work the board; `claim` refuses a task whose `--after` tasks aren't done, another member's task, or any claim on a paused or done team; `--force` overrides the first two, not the pause, a done team or a done task; `edit` changes only the flags you pass; `reopen` sends a done or blocked task back to open |
| `hive team wait [--task n] [--from role] [--any] [--timeout d]` | block until a task is done or blocked, a message arrives, or (`--any`) the board changes; print what happened |
| `hive team inbox [--wait] [--peek] [--timeout d]` | print the messages queued for this member, on every team it is on, and mark them delivered; `--peek` leaves them queued. Every other `hive team` command tells a member in one stderr line when mail waits for it: `✉ 3 messages wait for you (lead ×2, manager) · hive team inbox` |
| `hive team add <team> <role>=<tool>[:<model>]` · `rm <team> <role>` · `stop <team> [--yes]` | add a member · retire one, which reopens the tasks it had claimed · stop them all (asks first; `--yes` skips) |
| `hive team pause` · `resume` · `lead <team> <role\|none>` | pause delivery · resume it · change who leads |
| `hive team done <team> [--clean]` | mark the goal met: the team stays, folded with its history, and takes no more mail, members or tasks, and its tasks no longer move; `--clean` removes merged worktrees |
| `hive team mute <team> <role>` · `unmute <team> <role>` | pause hive's delivery to one member · let it go on |

**A plan in one file.** `hive team task add --file plan.toml` (`-` for stdin) adds a whole
plan in one call. Each table takes a title, and optionally a ref that later tasks can name,
an owner, a body, and the tasks it waits for: `after` names earlier refs in the file or
numbers already on the board.

```toml
[[task]]
ref   = "inventory"
title = "List the features"
owner = "manager"

[[task]]
title = "Write the report"
owner = "manager"
after = ["inventory"]

[[task]]
title = "Review it"
owner = "lead"
after = ["inventory", 3]
```

hive checks every task before adding any: a missing title, an unknown owner, a duplicate
or later ref, a number that isn't on the board, or an unknown key prints each problem with
its task's place and adds nothing. Owners are told only once the whole plan is in.
`--dry-run` prints `#5 would be added for manager · would wait for #3`, with the numbers the
tasks would get, then `dry run: nothing was added`.

Inside a member the team and the role are implied; an agent on two teams names the one
it means. A message is from the member's role, from `you` when you run the command
outside any agent, and otherwise from the agent that ran it (its session, or `team/role`
for a member of another team), so an agent is never taken for you. A team none of whose
members start isn't kept. `hive ls --json` rows gain `team` and `role`.

**Worktrees.** `--worktrees`, or the form's work row, gives each member a git worktree
and branch of its own, on `hive/<team>/<role>` under
`~/.local/share/hive/worktrees/<team>/<role>`, made from the team folder's HEAD as the
member starts. The lead stays in the team's folder, on the branch it has, and merges the
members' branches there, so the result lands on the branch you started from. hive checks
first that the folder is a git repository with a commit, and it only removes the
worktrees it made: a folder or branch already in a member's place fails that member
rather than taking someone's work. The brief names each member's branch, and changes not
committed in the team's folder aren't in the worktrees.

The tree's team header and `hive team board` show where each branch stands, read with
read-only git in the background (at most every ten seconds, and never while drawing):
`⎇ hive/api-v2/backend  ↑3 ↓1  5 files +210 −34  ✓ merges clean`, with a red
`✗ conflicts: web/app.tsx (+1)` when a dry merge can't settle, `merged ✓` when the base
already has every commit, and `· 2 uncommitted` when the worktree holds changes. A
shared-folder team gets one line under its roster: `⎇ feat/x · 4 files uncommitted`. At a
narrow width the diff stat goes first, then `↓`, then the branch name is cut—the merge
result always stays. `hive team board --json` carries the same numbers under
`worktrees.trees`.

**Shared files.** Each team gets a folder outside its repository, `<data dir>/teams/<team>/files`
(`~/.local/share/hive` unless `HIVE_HOME` or `XDG_DATA_HOME` says otherwise), where members
keep drafts and notes the whole team can read. Every member's window has `HIVE_TEAM_DIR`
pointing at it, the brief names it, and `hive team board` shows `files: <path> · N files`
(`files_dir` in `--json`). It stays when the team goes to the trash, so restore finds it;
purging the team removes it. `hive team report` turns the goal, members, tasks and their
notes, and the members' posts into Markdown for a PR description or a hand-off.

**Done.** `hive team done <team>` marks the goal met: the team stays in the tree, dimmed
and folded with its channel, and messages, posts, new members and new tasks are refused
from then on. Mail already queued is dropped. It stops nobody; `hive team stop` does that.
`--clean` removes the worktrees whose branches are merged into the branch the folder had
when the team started, with their branches. Anything with commits to merge, changes not
committed, or a member still running stays, and `hive team board` lists it under
"worktrees"; run `done --clean` again once it is dealt with.

**Waiting for the start.** `hive team new --wait` returns once each member has reported
its session, so the roster it prints names them; a tool that starts its session only with
its first message gets a stand-in ID, as `hive new --wait` gives one. Until a member reports,
`hive team stop` and `hive team rm` end the window it was started in, so a member that only
has a pane can still be stopped.

**Mute.** `hive team mute <team> <role>` stops hive from typing that member's mail into
its pane, for two members that write to each other without end. The mail still queues,
and `hive team inbox` still reads it; `unmute` delivers what waited at the member's next
idle.

**The trash.** `d` on a team, in the tree, moves the team and its members' sessions to
the trash together; it asks first, and refuses while a member runs. `t` shows the trash,
where a team keeps its members under it: `r` restores the team and its sessions, and `d`
deletes them for good, each member's session through its tool. A member's session that is
also on a team out of the trash stays, so one agent on two teams isn't taken from the
other.

## Picking the model: auto

hive can choose the model for a new agent, and the tool too, the way Copilot's
HydraFusion chooses between its models: it reads the prompt for the kinds of work it
asks for and how hard it is, then starts the lightest model that meets that bar. An
easy task doesn't spend a frontier model; a hard one doesn't get a fast one. The pick
happens once, at launch; hive never changes a running agent's model.

You choose how far a pick may reach:

| Mode | What auto does | How to ask |
| --- | --- | --- |
| `provider` | picks the tool and the model: every installed tool's models compete | `hive new auto`, or tool `auto` in the form |
| `model` | picks only the model, inside one tool | `hive new <tool> --model auto`, or model `auto` in the form; `hive new auto --mode model` uses the configured tool, else the parent's, else the first installed |

```toml
# ~/.config/hive/config.toml
[fusion]
mode = "model"     # what `auto` means without --mode: "provider" (the default) or "model"
tool = "claude"    # the tool "model" mode picks inside; in "provider" mode, the tool that wins ties
```

`hive new … --dry-run` prints what would start and why, without starting it:

```
$ hive new auto -p "design the migration of every session to the new schema" --dry-run
claude claude-opus-5-5
claude · claude-opus-5-5: the lightest of 24 that meet reasoning 8, coding 8
  hard: design, every, migration
  reasoning: design, migration
  coding: schema
```

**What a prompt needs.** hive looks for four kinds of work: reasoning (design, plan,
review, security, performance…), coding (implement, add, refactor, write tests…),
debugging (fix, crash, flaky, root cause…) and tool use (run, deploy, commit, lint…).
Each kind found gets a level: 4 for a light task (typo, rename, quick…), 6 for a
routine one, 8 when it is hard (architecture, across, every, carefully…), and more
for a long prompt or one with three or more steps. A prompt with none of the cues
counts as routine coding. Without a prompt, the session is open-ended and asks for a
strong model on everything.

**What a model offers.** Every model hive knows has a tier, which rates it the same
on each kind of work and gives it a speed: `frontier` (10, speed 3), `strong` (8,
speed 5), `balanced` (6, speed 7) and `fast` (4, speed 10). Claude, GPT, Gemini,
DeepSeek and a few other families come rated; `hive models` shows them, and shows
which models of a tool are unrated. The pick takes the models that meet every level
the prompt asks for, and among them the lowest total rating, then the cheaper (when
both have a price), then the faster, then one from the preferred tool. When nothing
meets the bar, the closest to it wins, and `--dry-run` says so.

**Rate limits.** A tool whose 5h rate-limit window is at 90% or more and hasn't reset yet
goes after every other tool's candidates, so auto doesn't start work on an account about
to hit its limit. A window older than 5h says nothing about now, and if every tool is
high nothing changes. Only Claude reports the windows, through `hive status --then` in its
status line. A tool you pin (`claude:auto`) is never moved to another tool. `--dry-run`
says why: `claude ranked down: 5h window at 93%, resets 14:20`.

These are hive's starting ratings, not measurements. Change them, or rate a model
hive doesn't know, in `config.toml`; a rating set by hand replaces the tier's:

```toml
[[model]]
name      = "gpt-6-luna"
tier      = "strong"
debugging = 9          # reasoning, coding, debugging, tool_use, speed: 1 to 10
```

**What a tool can run.** hive asks each tool: opencode lists its models
(`opencode models`), Antigravity lists its own (`agy models`), and Claude Code,
Copilot CLI and Codex have the lists hive ships with, plus every model their past
sessions used, as the tool itself reported it. A
tool from config lists its models with `models = [...]` in its `[[agent]]` table,
which also replaces a built-in tool's list. Only a tool whose start command has a
`{model}` placeholder can be given a model; the built-in ones have it, and a `new`
you set in config needs it too.

## How linking works

Any agent can spawn any agent, in any direction; linking lives in hive's core, not in
the adapters. When a session first reports in, its parent is the first of:

1. the parent the event names (opencode's own subagents, Claude's `SubagentStart`);
2. the launch record hive made for the session's tmux pane;
3. the nearest ancestor process that is a live session;
4. `HIVE_PARENT`, exported by integrations that can pass it to their shell commands;
5. an adapter's own variable, such as `CLAUDE_CODE_SESSION_ID` or
   `ANTIGRAVITY_CONVERSATION_ID`.

Copilot CLI does not expose a session-ID environment file or child-shell export
hook, so its children use process ancestry when the parent is still running.

Codex runs its interactive sessions through a shared `codex app-server` daemon, and
its hooks run there, not under the TUI in your pane. hive never treats the daemon as
a session: when a Codex session reports in, hive finds its TUI through the window it
opened for it, or as the only Codex TUI in that folder; two Codex TUIs in one folder
stay apart until one of them ends. Codex exports `CODEX_THREAD_ID` to the commands
it runs, so what a Codex session spawns links to it even through the daemon. Codex's
own spawned agents are separate threads; they appear as subagents under the thread
that spawned them.

### Sessions from before hive

`hive sync` (run by `hive ls`) imports each tool's own history: Claude transcripts
(`~/.claude/projects`), opencode's database, Copilot CLI's session store
(`~/.copilot/session-store.db`, opened read-only) plus session-state event logs,
Codex's rollouts (`~/.codex/sessions`) plus its state database (`~/.codex/state_*.sqlite`,
opened read-only) for thread names and spawned-agent links, and Antigravity's
conversation transcripts under `~/.gemini/{antigravity,antigravity-cli,antigravity-ide}/brain`
plus its `conversation_summaries.db` (opened read-only) for titles, folders and
subagents. Only what changed since the last sync is read, so it takes milliseconds
after the first run.

Past spawns are found in the shell commands every session ran, in any direction:
`opencode run --title X` inside Claude, `claude -p` inside opencode, `codex exec`
inside either, and so on. A command is matched to the session it started by title
first (loop titles like `review-p$i` match every run), then by start time and folder;
a command continuing a session by ID (`opencode run -s ses_…`, `codex resume <id>`)
only links sessions nothing else claims.

A running agent that never reported in (started before `hive install`) is matched to
its transcript when that is unambiguous: it is the only such process of its tool in
its folder, and exactly one session there was active since it started.

## Adding or changing a tool

A tool hive doesn't ship with is a few lines of config, and so is a change to a
built-in one:

```toml
# ~/.config/hive/config.toml ($XDG_CONFIG_HOME/hive/config.toml; HIVE_CONFIG overrides)
[[agent]]
name     = "aider"
new      = ["aider", "--message", "{prompt}"]
resume   = ["aider", "--restore-chat-history"]
headless = ["--message"]

[[agent]]  # a built-in tool: only the fields given change
name = "opencode"
new  = ["opencode", "--model", "{model}", "--prompt", "{prompt}"]
models = ["deepseek/deepseek-v4-pro", "deepseek/deepseek-flash"]
```

`new` and `resume` are the commands that start and reopen a session: `{prompt}` is the
first message, `{session}` an ID hive picks for it, `{id}` the session to reopen,
`{model}` the model to start with, and a flag right before an empty placeholder is
dropped with it. `process` names the tool's processes (by default, the program `new`
runs); `headless`, `title_flags`, `session_flags` and `parent_env` help link past
spawns, as in the built-in adapters; `models` lists the models the tool runs, for
`auto` to pick from. A new tool reports through `hive hook <name>`, below. The same
file holds `[alerts]` (above) and `[fusion]`. A config with mistakes is ignored, and
`hive doctor` says what is wrong with it.

## Any tool can report

```sh
echo '{"event":"start","session_id":"abc","pid":1234,"title":"refactor","cwd":"/src"}' \
  | hive hook mytool
```

Events: `start`, `prompt`, `busy`, `idle`, `attention`, `end`, `update`. Optional
fields: `parent_id` (`<tool>:<id>`), `internal`, `headless`, `at` (epoch ms). The same
fields work as flags: `hive hook mytool --event start --session abc`.

## Debugging

Hooks never print. Errors go to `~/.local/share/hive/hive.log`; routine lines are
marked `INFO` and failures `ERROR`. `hive doctor` counts only the `ERROR` lines from
the last day, and shows the last three. Set `HIVE_DEBUG=1` in an agent's environment
to log every linking decision. `HIVE_HOME` moves the database and log elsewhere;
`HIVE_TMUX_SOCKET=name` points hive at a named tmux server (`tmux -L name`).

## Releases

Every push to `main` that passes CI and changes more than documentation becomes a
release: CI tags the next patch version, builds the binaries for macOS and Linux,
publishes the GitHub release, and updates the Homebrew cask. Put `#minor` or `#major`
in the first line of a commit message to bump that part instead; the rest of a message
can mention the tokens freely. To pick the bump by hand, run the CI workflow from the
Actions tab on `main`.

## Feedback

Bugs, ideas and requests for other agents go in
[issues](https://github.com/SadriShehu/hive/issues/new/choose). For a bug, the output of
`hive --version` and `hive doctor` says most of what's needed.

## License

MIT — see [LICENSE](LICENSE).
