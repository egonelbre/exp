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
  SAT solver. The main table `T` instead gives each state its own 6-bit field
  in a 64-bit row, so it needs no search (2 KiB instead of 1 KiB). `T32` is the
  article-style 32-bit table; its offsets come from a small backtracking search
  (`searchOffsets` in the tests).
* The variants also skip all-ASCII blocks when not inside a code point.

The SYNC state, and the interleaved chains over chunks that overlap by 4 bytes,
come from the article.

For comparison, `Lookup` is a Go port of the SIMD UTF-8 validation of
[simdutf](https://github.com/simdutf/simdutf) ("lookup" algorithm from
`src/generic/utf8_validation/utf8_lookup4_algorithm.h`, by John Keiser and
Daniel Lemire, "Validating UTF-8 In Less Than One Instruction Per Byte",
Software: Practice and Experience, 2021), written with `simd/archsimd`. It is
used under simdutf's MIT license, reproduced in `simdutf.go`.

## Variants

| Function | Description |
|---|---|
| `Valid1` | single chain |
| `Valid2` | two chains per 32-byte block, as in the article |
| `Valid3` | `Valid2` plus the ASCII block skip |
| `V<block>x<chains>` | generated: `<chains>` interleaved chains per `<block>`-byte block, indexing the table with bytes taken from 8-byte word loads |
| `B<block>x<chains>` | generated: the same, with one load per byte |
| `S<block>x<chains>`, `SB32x2` | generated: the same, using the 32-bit table `T32` |
| `A32x2`, `A64x4` | generated: `V32x2`, `V64x4` with the all-ASCII check done with `simd/archsimd` |
| `Lookup` | simdutf port with `simd/archsimd` |
| `Hybrid` | `Lookup` with a cheaper end: the scalar DFA below 16 bytes, the remainder in 16-byte chunks with an overlapping last chunk, no early exit |

`go generate` regenerates `valid_gen.go` and `valid_simd_gen.go` from `gen.go`.

`Lookup` and the `A` variants need a Go 1.28 development toolchain (gotip),
whose `simd/archsimd` has `ConcatWindow` (EXT) and `LookupOrZero` (TBL) on
arm64. They build on arm64 and amd64; on amd64 without AVX they fall back to the
scalar code. Go 1.27 builds the package without them.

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

### SIMD

Apple M4 Max, GiB/s, gotip (master):

| input | `utf8.Valid` | `V32x2` | `V64x4` | `A64x4` | `Lookup` | `Hybrid` |
|---|---|---|---|---|---|---|
| ascii | 93.4 | 51.0 | 71.0 | 90.1 | 78.8 | 105.7 |
| chinese | 2.80 | 6.47 | 5.79 | 6.87 | 13.1 | 12.9 |
| mixed | 2.31 | 6.56 | 5.77 | 6.75 | 13.2 | 13.0 |
| latin | 1.94 | 6.45 | 5.82 | 6.84 | 13.2 | 12.9 |
| english | 14.9 | 17.5 | 9.04 | 10.9 | 21.5 | 21.1 |

`english` is mostly ASCII with one "é" about every 110 bytes.

`Lookup` checks 16 bytes with 3 table lookups and about 15 other vector
instructions, independently of the bytes before it, so it is about twice as
fast as the best DFA on non-ASCII text. Its ASCII path is slower than
`utf8.Valid`, which checks 64-byte blocks with plain 64-bit loads.

`Hybrid` mostly helps short inputs (ns per call):

| input | `utf8.Valid` | `Valid3` | `Lookup` | `Hybrid` |
|---|---|---|---|---|
| ascii, 16 B | 6.11 | 6.09 | 6.08 | 2.99 |
| ascii, 32 B | 6.52 | 2.15 | 6.42 | 3.58 |
| ascii, 63 B | 6.50 | 10.6 | 6.63 | 4.58 |
| ascii, 100 B | 5.26 | 3.69 | 6.59 | 4.62 |
| mixed, 16 B | 9.17 | 6.04 | 6.37 | 3.38 |
| mixed, 63 B | 29.8 | 15.8 | 6.95 | 6.00 |
| mixed, 200 B | 94.5 | 40.5 | 19.0 | 15.6 |

Its faster ASCII loop comes from slicing the 64-byte block through an array
pointer, which removes the bounds checks of the four 16-byte loads; it is not
caused by dropping the early exit.

The DFA itself cannot be vectorized with `simd/archsimd`: one chain per lane
would need a lookup indexed by byte class and state (about 120 entries), but
`LookupOrZero` takes a single 16-byte table and arm64 has no gathers. archsimd
only helps the all-ASCII check: `A64x4` checks a 64-byte block with 4 vector
loads, 3 ORs and one `UMAXV`, and loads the 8 words for the DFA only when the
block has a non-ASCII byte, which also makes its DFA path faster than `V64x4`.
`A32x2` is about 7% slower than `V32x2` on non-ASCII text.

The amd64 code was tested under qemu (with and without AVX) but not
benchmarked.

### 32-bit table

On arm64 the 32-bit table `T32` is slower (GiB/s, chinese input; mixed is the
same within 2%):

| | `32x2` | `32x4` | `64x4` | `64x8` | `b32x2` |
|---|---|---|---|---|---|
| `T` (64-bit) | 6.66 | 6.39 | 5.37 | 5.12 | 5.32 |
| `T32` | 4.32 | 4.90 | 4.51 | 4.63 | 4.40 |
| `T`, arm64 compiler change | 7.52 | 7.62 | 8.09 | 5.98 | 5.32 |
| `T32`, arm64 compiler change | 4.91 | 5.85 | 6.18 | 5.68 | 4.65 |

The Go compiler lowers a `uint32` shift on arm64 to a 64-bit shift of the
zero-extended value, so `s & 31` stays as an extra `AND` on the dependency chain
of every step. With `T`, the 64-bit shift masks `s & 63` itself and the `AND`
disappears. A 32-bit layout whose 6-bit fields always have the top bit clear
would avoid the `AND`, but none exists for these 10 states. On amd64, `SHRL`
masks the count to 5 bits, so `T32` should not pay this cost there (not
measured). ASCII throughput is the same with either table.
