# utf8dfa

UTF-8 validation with a shift-based DFA, following
["A Better UTF-8 Automaton"](https://orlp.net/blog/utf8-dfa/) (orlp.net).
The article in turn credits Per Vognsen's shift-DFA and Björn Höhrmann's
DFA-based UTF-8 decoder.

Each transition is one table lookup and one shift:

```go
state = T[b] >> (state & 63)
```

Differences from the article:

* The article packs 5-bit offsets into 32-bit rows, with constants found by a
  SAT solver. Here each state has its own 6-bit field in a 64-bit row, so the
  table is built directly in `init` (2 KiB instead of 1 KiB).
* The variants also skip all-ASCII blocks when not inside a code point.

The SYNC state, and the interleaved chains over chunks that overlap by 4 bytes,
come from the article.

## Variants

| Function | Description |
|---|---|
| `Valid1` | single chain |
| `Valid2` | two chains per 32-byte block, as in the article |
| `Valid3` | `Valid2` plus the ASCII block skip |
| `V<block>x<chains>` | generated: `<chains>` interleaved chains per `<block>`-byte block, indexing the table with bytes taken from 8-byte word loads |
| `B<block>x<chains>` | generated: the same, with one load per byte |

`go generate` regenerates `valid_gen.go` from `gen.go`.

## Results

Apple M4 Max, GiB/s, `go test -bench Valid`:

| input | `utf8.Valid` | `V32x2` | `V64x4` | `B32x2` |
|---|---|---|---|---|
| ascii | 93.7 | 51.8 | 71.2 | 26.9 |
| chinese | 2.86 | 6.69 | 5.79 | 5.43 |
| mixed | 2.38 | 6.68 | 5.77 | 5.47 |
| latin | 2.05 | 6.73 | 5.83 | 5.53 |

With an arm64 compiler change that turns `t[(w>>n)&0xff]` into `UBFX` plus a
scaled load (one instruction less per step), the word-load variants get 14–42%
faster. `V64x4` then reaches 8.0–8.2 GiB/s on non-ASCII input, about 2.9x
`utf8.Valid`.
