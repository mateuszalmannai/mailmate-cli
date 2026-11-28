# mailmate-cli

A read-only command-line tool that searches and reads the local message store of [MailMate](https://freron.com/), the macOS email client, and prints JSON. It is meant for AI coding agents such as [Claude Code](https://claude.com/claude-code), which can run it as an ordinary shell command, but it is just as usable by hand.

It cannot change your mail. No command moves, tags, flags, marks as read or deletes a message, and it opens MailMate's files only for reading. To organise your mail, let the agent analyse it and propose changes, and make the changes yourself in MailMate or with your provider's server-side rules.

## Requirements

- macOS with MailMate set up for at least one IMAP account.
- Go 1.26 or later to build it.

## Install

```bash
go install github.com/mateuszalmannai/mailmate-cli@latest
```

This puts `mailmate-cli` in `$(go env GOPATH)/bin`. To build from a clone instead, run `go build` in the repository.

## Commands

| Command | What it prints |
|---------|----------------|
| `mailmate-cli mailboxes` | Every mailbox, including empty ones, with message, unread and byte counts and its date range. |
| `mailmate-cli stats --by sender` | Messages grouped by `sender`, `domain`, `list`, `mailbox`, `account`, `year`, `month` or `tag`, with counts of unread, flagged and mailing-list mail and total bytes. `--sort` takes `messages`, `bytes`, `unread`, `newest` or `stale`. |
| `mailmate-cli search [query]` | Messages newest first. The query matches subject, from, to and cc; `--body` also searches the text. |
| `mailmate-cli show <message://URL>` | One message with its body. HTML-only mail is converted to text. It also accepts a Message-ID. |
| `mailmate-cli tags` | The tags defined in MailMate's preferences. |

`search` and `stats` take these filters:

- `--from`, `--account`, `--mailbox`: substring matches. `--account` also matches the account's email address.
- `--tag NAME`: has this MailMate tag.
- `--since D`, `--before D`: an ISO date (`2026-10-01`) or an age (`30d`, `8w`, `6m`, `2y`).
- `--unread`, `--flagged`: MailMate's read and flagged state.
- `--list`: mailing-list mail, meaning it has a `List-Id` or `List-Unsubscribe` header.

Add `--pretty` to indent the JSON. Run `mailmate-cli --help` for everything else.

Examples:

```bash
# Who sends the most mailing-list mail?
mailmate-cli stats --by sender --list --top 20 --pretty

# Which mailboxes take the most space?
mailmate-cli stats --by mailbox --sort bytes

# Everything older than two years in the Archive mailbox
mailmate-cli search --mailbox Archive --before 2y --limit 0
```

Messages are identified by MailMate's `message://` URLs, built from the `Message-ID` header (`message://%3Cabc123@example.com%3E`). Pasting one into a browser or note opens the message in MailMate.

## Use with Claude Code

`skills/mailmate/SKILL.md` is a [Claude Code skill](https://code.claude.com/docs/en/skills) that explains the commands and a cleanup workflow in which Claude analyses and proposes, and you decide and act. Link it into your skills folder:

```bash
ln -s "$PWD/skills/mailmate" ~/.claude/skills/mailmate
```

To let Claude run the tool without asking each time, allow it in `~/.claude/settings.json`:

```json
{
  "permissions": {
    "allow": ["Bash(mailmate-cli:*)"]
  }
}
```

## How it works

MailMate keeps a copy of each downloaded message as an `.eml` file:

```
~/Library/Application Support/MailMate/Messages.noindex/IMAP/
  <account>/
    <mailbox>.mailbox/
      Messages/
        <uid>.eml
```

Each command reads the headers of every file in parallel. On a store of about 30,000 messages that takes under a second, so there is no index to keep up to date. Read state, flags and tags come from MailMate's header database (`Database.noindex/Headers/#flags.cache` and `message-id.cache`), and tag names from `Tags.plist`. Only mail that MailMate has downloaded can be found.

Set `MAILMATE_DIR` to read a MailMate data folder somewhere other than `~/Library/Application Support/MailMate`.

## Credits and licence

The reading of MailMate's store, including the format of its header database, is a Go port of the Python store layer of [mailmate-mcp](https://github.com/huckncatch/mailmate-mcp) by Jim McCarty. Like that project, this one is licensed under the GNU General Public License v3.0; see `LICENSE`.
