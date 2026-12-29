# How well Claude reads briefs

Written by `make eval`, do not edit. The sample briefs with the expected answers are in `backend/internal/eval/briefs.json`, the answers of Claude in `answers.jsonl` next to this file.

| Briefs | Read correctly | Would reach people whom the brief does not mean |
|---|---|---|
| Held out: **the score** | **9 of 10** | 0 |
| For improving the prompt | 20 of 20 | 0 |

A brief is read correctly if the rule has the expected conditions. If something in the brief does not fit, the campaign has to stop and name every such request, and nothing else.

Model `claude-opus-5-6`, asked on 29 December 2026. 30 calls took 76452 input and 2904 output tokens, about 0.36 dollars.

## Mistakes

Only those in the briefs for improving the prompt. The mistakes in the held-out briefs are counted but not shown: whoever fits the prompt to them makes the score worthless.

None.
