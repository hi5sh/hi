# Which models can change a part by chat

Read this when the user wants to choose or change the model of
`DesignChat`. It is what was measured, not advice: this skill prefers no
model. Show the user the rows that fit what they ask for (cheap, fast, a
maker they trust, one on their own machine), and let them choose.

Tried on 23 December 2026 with this skill's code: a Raspberry Pi 5 case
with 99 bodies, two requests in one chat, three times for each model.

1. "remove vent holes on the top lid"
2. "add honey comb vent holes on the top lid where the fan is"

| Model on OpenRouter | Vents | Honeycomb | Cost of both | Time for both | What went wrong |
|---|---|---|---|---|---|
| `anthropic/claude-haiku-5.5` | 3 of 3 | 3 of 3 | $0.03 | 1 min 35 s |  |
| `deepseek/deepseek-v4.1-flash-1214` | 3 of 3 | 3 of 3 | $0.07 | 2 min 49 s |  |
| `openai/gpt-6.1-terra` | 3 of 3 | 3 of 3 | $0.19 | 2 min 12 s |  |
| `google/gemini-3.8-flash` | 3 of 3 | 3 of 3 | $0.23 | 3 min 36 s |  |
| `anthropic/claude-sonnet-5.6` | 3 of 3 | 3 of 3 | $0.33 | 1 min 17 s |  |
| `google/gemini-helium` | 3 of 3 | 3 of 3 | $0.34 | 2 min 33 s |  |
| `openai/gpt-6.2-sol` | 3 of 3 | 3 of 3 | $0.36 | 2 min 5 s |  |
| `z-ai/glm-5.4` | 3 of 3 | 3 of 3 | $0.80 | 3 min 49 s |  |
| `openai/gpt-6.3-astra` | 3 of 3 | 3 of 3 | $1.05 | 2 min |  |
| `qwen/qwen4-35b-a3b` | 3 of 3 | 2 of 3 | $0.01 | 2 min 27 s | Stopped once before it did the work |
| `openai/gpt-6-luna` | 3 of 3 | 2 of 3 | $0.03 | 2 min 51 s | Pockets, not holes, once |
| `mistralai/mistral-5-flash` | 2 of 3 | 3 of 3 | $0.06 | 4 min 48 s | Closed every opening once |
| `qwen/qwen4-max` | 3 of 3 | 2 of 3 | $0.28 | 6 min 13 s | Too slow once |
| `stepfun/step-5` | 3 of 3 | 2 of 3 | $0.60 | 3 min 53 s | Round holes, not hexagons, once |
| `z-ai/glm-5.3-flash` | 3 of 3 | 1 of 3 | $0.05 | 6 min 57 s | Too slow twice |
| `xiaomi/mimo-v2.6-pro` | 3 of 3 | 1 of 3 | $0.09 | 7 min 16 s | Too slow twice |
| `tencent/hy4` | 3 of 3 | 1 of 3 | $0.51 | 8 min 49 s | Too slow twice |
| `moonshotai/kimi-k3.1-pro` | 1 of 3 | 3 of 3 | $0.70 | 5 min 46 s | Closed every opening twice |
| `x-ai/grok-4.7` | 2 of 3 | 2 of 3 | $1.04 | 6 min 33 s | Closed every opening once, too slow once |
| `meta/muse-glimmer-1.5` | 0 of 3 | 3 of 3 | $0.13 | 2 min 56 s | Closed too much each time |
| `minimax/minimax-m4` | 1 of 3 | 1 of 3 | $0.64 | 12 min | Too slow in two runs |

- Sorted by how many were right, then by cost. Among those with all six
  right, the order is only the cost.
- **Right was measured on the part**: only the five vents closed, at least
  seven hexagons through the lid over the fan, and all else unchanged.
- Cost is the average of three runs, and time the middle one. A request
  stopped after 6 minutes ("too slow"), and counts as 6.
- Three tries on one part show that a model can do it, not that it never
  fails. Claude, which Anthropic makes, ran the test.

## Before the app uses one

- **Check that it is still there, and its price**: names and prices change.
  A newer model that isn't in the table may be better.
- **Try it on the user's own parts**, three times each, with what people
  really ask. Measure the part after each: a model says "done" when it is
  wrong. In this test one made pockets and called them vents.
- Tell the user the cost, the time, and who gets the words, the
  measurements and the pictures: the model's maker or host.
- Keep the name in one setting, so that it can change again.
