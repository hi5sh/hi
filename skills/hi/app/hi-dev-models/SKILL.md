---
name: hi-dev-models
description: Use the org's own models (an endpoint such as dgx/qwen4-35b-a3b) from the hi app's code and from the dev box, at no cost - for bulk work like extracting fields, sorting, tagging, classifying and summing up text, or reading pictures in volume. Use when the app calls a model ($OPENROUTER_BASE_URL), when choosing a model for the app, when a model's cost matters, or when the user mentions the DGX, the farm, local models or the org's own models.
---

# The org's own models

The org may run its own model servers (an *endpoint*, as `dgx`). The
admins add them in Server → Models. Their models cost nothing and keep the
data in the org. hi sends calls there for the app, with the key: you never
see a key or an address.

Each one is named `<endpoint>/<model>`, as `dgx/qwen4-35b-a3b`, and is
called like any OpenRouter model, through OpenAI's chat API:

| Where | Address |
|---|---|
| The app's code (production, the preview) | `$OPENROUTER_BASE_URL` with `$OPENROUTER_API_KEY`, as for any model |
| This dev box | `$HI_MODELS_URL`: only the org's own models, for trying them |

## Which models there are

```bash
curl -s "$HI_MODELS_URL/models" | jq -r '.data[] | "\(.id)\n  \(.description)\n"'
```

The org's own models come first in `GET $OPENROUTER_BASE_URL/models` too.
Each one's `description` says its limits: what it reads (text, pictures;
never sound or video), how many calls this machine sends it at once, and
where its calls go when it is down. An empty list means the org has none:
use OpenRouter's models.

## When to use one

- **Yes**: bulk work, where volume makes cost count: extracting fields
  from many documents (after hi's reader made them Markdown, the
  hi-dev-read skill), tagging, sorting, classifying, summing up text,
  short answers from given text, reading pictures in volume.
- **No**: the hardest reasoning, long code, a chat with a person where
  speed matters, sound and video, or anything needing a model it isn't.
  Use an OpenRouter model for those.

It is shared with other apps and a crawler, so it is slower when busy:
send calls from the app's background work with a long timeout (10
minutes), not inside a web request, and don't send more at once than its
description says.

## Calling one

```python
from openai import OpenAI
client = OpenAI(base_url=os.environ["OPENROUTER_BASE_URL"], api_key=os.environ["OPENROUTER_API_KEY"], timeout=600)
r = client.chat.completions.create(
    model="dgx/qwen4-35b-a3b",
    messages=[{"role": "user", "content": "Give the invoice number and total as JSON:\n\n" + markdown}],
    response_format={"type": "json_object"},
    reasoning_effort="low",          # none, low, medium, high
)
```

```bash
curl -s "$HI_MODELS_URL/chat/completions" -H 'Content-Type: application/json' \
  -d '{"model":"dgx/qwen4-35b-a3b","messages":[{"role":"user","content":"Say hi"}]}'
```

- Thinking: `reasoning_effort` or `reasoning.effort`; hi turns it into
  what the endpoint takes. `none` turns thinking off.
- OpenRouter's own fields (`provider`, `models`, `plugins`, `transforms`)
  are left out for an endpoint: it has one place to run.
- The answer's header `X-Hi-Via` says where it ran: the endpoint, or
  `openrouter` when the endpoint was down and the call went to the
  OpenRouter model it is (at that model's price).
- Each call is in the app's spend at $0, `via` the endpoint.

## In the dev box

`$HI_MODELS_URL` takes only the org's own models: try a prompt on a few
real inputs before the app sends thousands. Any other model is refused
here; the app's code reaches it at `$OPENROUTER_BASE_URL` in the preview
and production. Don't ask for an endpoint's address or key, and don't
call it directly: the box can't reach it, and a call around hi skips the
queue the pages hi reads go first in.
