# AI sessions

The project was built with Claude Code. These are its raw session logs, one `.jsonl` file per session, copied from `~/.claude/projects/`. The logs of subagents, such as the `reviewer`, are in `<session>/subagents/`.

| Session | When (UTC) | What it was about |
|---|---|---|
| `ac84e359-…` | 25 to 26 December 2026 | The case, and the first nine decisions |
| `4187a5ff-…` | 25 to 26 December 2026 | Continues the first one and starts with a copy of it: plan, step 1, the `reviewer` agent |
| `805d67b1-…` | 26 to 30 December 2026 | Steps 2 to 16 |
| `b3570e74-…` | 30 December 2026 | Step 17 and the start of step 18: README, clean clone, code review, these logs |
| `2f207fde-…` | 30 December 2026 | Step 18: code review of the last commits, the commit and push of these logs |

## What was changed

Nobody's words were summarized. `2f207fde-…` goes up to the push that finished step 18, see below. A script replaced these parts with a note such as `[masked]`:

- mail addresses, names of other people, account ids and the name of another computer
- the results of the mail connector: a private mail thread. The requirements in it are in `docs/case.md`.
- lists of private files, from a search for the case document
- the private instructions and one private skill that the developer uses in all projects
- the names of other projects

The logs contain no API key and no password. The password `campaign` belongs to the database in `docker-compose.yml`.

## What is missing

- The conversation before the first session. The developer used Duet, a personal Claude assistant, only to read the mail and take the text of the case out of it. Nothing about the solution was discussed there. There is no share link, because that conversation also holds many private things.
- What came after step 18 in `2f207fde-…`. The developer went on with other things in the same session, such as the delivery mail and a review of the project. They changed no file.
- Sessions about the case that did not build the application: `2bd32444-…` asked for a simple explanation of the segmentation, `f70a295b-…` is a rewound copy of `2f207fde-…`, `7db86a27-…` asked how a rewind shows in the logs, and one session of 31 December 2026 added the log of step 18 here.
- `51059588-…`, of 30 December 2026. The developer keeps it private.
- One session in the same folder, of 27 December 2026. It is private and has nothing to do with this project.
- Long tool outputs that Claude Code stores in separate files. The logs show the beginning of each.
- The last messages of `b3570e74-…`: a log cannot contain its own copying.
