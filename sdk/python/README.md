# tingly (Python SDK)

Turn a Python function into a tb provider, and call tb from Python. Zero
dependencies. Design notes: [`.design/python-sdk.md`](../../.design/python-sdk.md).

## Write a provider

```python
import tingly

@tingly.image("qwen-image-2.1")
def generate(prompt):
    return pipe(prompt).images[0]      # bytes or a PIL image

tingly.serve()                          # http://0.0.0.0:8765/v1
```

| decorator | serves | your function gets | returns |
|---|---|---|---|
| `openai_chat(model)` / `chat` | `/v1/chat/completions` | `messages` | `str` or a ChatCompletion dict |
| `openai_responses(model)` / `responses` | `/v1/responses` | `input` | `str` or a Response dict |
| `anthropic_message(model)` / `message` | `/v1/messages` | `messages` | `str` or a Message dict |
| `image(model)` | `/v1/images/generations` | `prompt` | `bytes`, a PIL image, or a list |
| `image_edit(model)` | `/v1/images/edits` | `prompt`, `images` (`list[bytes]`) | same as `image` |

Values arrive exactly as the caller sent them. Other body fields are passed
only if your function declares them: `def generate(prompt, size=None)` also
gets `size`, `model` works the same way, and `**kw` gets everything. Several
models can share one process; they're listed on `/v1/models` and routed by
`model`. Streaming clients work: the whole reply arrives as one chunk.

[`examples/image.py`](examples/image.py) is a runnable image provider with a
fake model.

### Register it in tb

- **Connect AI → Self-hosted → Custom endpoint**, OpenAI,
  `http://localhost:8765/v1`, no key. For images, add an `imagegen` rule
  pointing at it. For text, `openai_chat` is usually all you need: tb
  translates Anthropic and Responses clients into Chat.
- To receive Anthropic requests natively (`anthropic_message`), use **Dual
  endpoint** instead, Anthropic URL `http://localhost:8765`, and give it any
  placeholder key (e.g. `not-required`) — tb's Anthropic client refuses an
  empty one.

## Your own `Server`

`tingly.*` and `tingly.serve()` use a default `tingly.Server`. Create your
own for `.tb` (a client back into tb), several servers in one process, or
tests — same methods:

```python
from tingly import Server

srv = Server(tb_base_url="http://localhost:12580", tb_token="...")  # or TINGLY_BASE_URL / TINGLY_TOKEN

@srv.openai_chat("relay")
def relay(messages):
    return srv.tb.chat(model="claude-opus-4-8", messages=messages)

srv.run(port=8765)
```

More examples:

```bash
cd sdk/python
TINGLY_BASE_URL=http://localhost:12580 TINGLY_TOKEN=<gateway token> python examples/relay.py   # all three text protocols
TINGLY_BASE_URL=http://localhost:12580 TINGLY_TOKEN=<gateway token> python examples/fanout.py  # ask several models, merge
python examples/image.py
python examples/test_vmodel.py --config examples/test_vmodel.json  # scripted mock: message / ls tool call / thinking+ls
```

### Provider modes: fuse / advisor

Two provider-level compositions live in the optional `tingly.modes` module
(importing `tingly` does not import it). They are **separate providers** — one
process and one tb provider row each — and both call other tb models back
through `Server.tb`:

- **fuse** — `examples/fuse_mode.py` (default port 8770): send one request to
  several models in parallel and return one action. Presets: `fuse` (first,
  the default), `fuse-vote` (majority), `fuse-judge` (a judge picks; only when
  `TINGLY_FUSE_JUDGE` is set). Tool calls are returned whole, never spliced.
- **advisor** — `examples/advisor_mode.py` (default port 8771): a weak worker
  answers, then (by trigger `before_final` / `on_tools` / `always`) asks a
  stronger model for advice and produces the final action. Presets: `advisor`,
  `advisor-tools`, `advisor-always`, `advisor-strict`, `advisor-direct`, and
  the direct variants `advisor-tools-direct` / `advisor-always-direct`.
  `max_escalations=1`; graceful degradation by default, `strict` raises.

Defaults are fixed in each sample; override with `TINGLY_FUSE_MODELS`,
`TINGLY_FUSE_JUDGE`, `TINGLY_FUSE_TIMEOUT`, `TINGLY_ADVISOR_WORKER`,
`TINGLY_ADVISOR_MODEL`, `TINGLY_ADVISOR_MAX_ESCALATIONS`,
`TINGLY_ADVISOR_TIMEOUT`. `TINGLY_BASE_URL` / `TINGLY_TOKEN` are the gateway
each plugin calls back into.

Run the two providers, then register each (create provider → discover models →
create rule) with its own script:

```bash
TINGLY_BASE_URL=http://localhost:12580 TINGLY_TOKEN=<gateway token> \
  TINGLY_FUSE_MODELS=model-a,model-b python examples/fuse_mode.py
TINGLY_BASE_URL=http://localhost:12580 TINGLY_TOKEN=<gateway token> \
  TINGLY_ADVISOR_WORKER=model-fast TINGLY_ADVISOR_MODEL=model-strong \
  python examples/advisor_mode.py

python scripts/register_fuse.py    --tb http://127.0.0.1:12580 --token "<UserToken>"
python scripts/register_advisor.py --tb http://127.0.0.1:12580 --token "<UserToken>"
```

`--token` here is tb's UserToken (admin plane); each plugin's `TINGLY_TOKEN`
is the gateway token. Design and limits: [`.design/vmodel-sdk-modes.md`](../../.design/vmodel-sdk-modes.md).

## Call tb

```python
from tingly import Client, text_of

tb = Client(base_url="http://localhost:12580", token="...")   # gateway token
print(text_of(tb.chat(model="gpt-4o", messages=[{"role": "user", "content": "hi"}])))
```

### Quota

Typed from tb's `openapi.json`. Generate the models once (needs `pydantic`,
e.g. `pip install -e '.[quota]'`):

```bash
task gen:py:quota
```

```python
tb = Client(base_url="http://localhost:12580", token="...", admin_token="...")  # admin_token: tb's UserToken, defaults to token
tb.quota_summary()
tb.list_quota()
tb.get_quota(provider_uuid)
```

## Tests

```bash
task gen:py:quota                      # from repo root, once: the quota tests need it
cd sdk/python && python -m unittest discover tests
task test:py:e2e                       # from repo root: builds tb, runs both test_e2e*.py
```

`test_e2e_fuse.py` and `test_e2e_advisor.py` run the two providers against a
real tb and a scripted `tingly-box vmodel` downstream, fully on loopback in a
throwaway HOME/data dir. With a prebuilt binary, skip the build:

```bash
cd sdk/python && TINGLY_TB_BIN=/path/to/tb \
  python -m unittest discover tests -p 'test_e2e*.py' -v
```
