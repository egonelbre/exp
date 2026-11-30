package utf8dfa

import (
	"bytes"
	"math/rand/v2"
	"strings"
	"testing"
	"unicode/utf8"
)

var validators = []struct {
	name  string
	valid func([]byte) bool
}{
	{"dfa1", Valid1},
	{"dfa2", Valid2},
	{"dfa3", Valid3},
	{"32x2", V32x2},
	{"32x4", V32x4},
	{"64x4", V64x4},
	{"64x8", V64x8},
	{"128x8", V128x8},
	{"b32x2", B32x2},
	{"b32x3", B32x3},
	{"b64x2", B64x2},
	{"b64x3", B64x3},
	{"b64x4", B64x4},
	{"s32x2", S32x2},
	{"s32x4", S32x4},
	{"s64x4", S64x4},
	{"s64x8", S64x8},
	{"sb32x2", SB32x2},
}

// TestTable32 checks that every state's 5-bit field in every T32 row holds the
// offset of the next state. If it does not, for example after changing the
// DFA, it searches for offsets that work.
func TestTable32(t *testing.T) {
	bad := 0
	for b := 0; b < 256; b++ {
		for s := 0; s < nStates; s++ {
			got := T32[b] >> off32[s] & 31
			if want := off32[next(s, byte(b))]; got != want {
				bad++
				if bad <= 5 {
					t.Errorf("state %d, byte %#x: got offset %d, want %d", s, b, got, want)
				}
			}
		}
	}
	if bad > 0 {
		if off, ok := searchOffsets(); ok {
			t.Errorf("these offsets work: %v", off)
		} else {
			t.Errorf("no offsets work")
		}
	}
}

// searchOffsets finds distinct offsets in [0, 31] for the states such that
// overlapping 5-bit fields agree in every row, by backtracking over the
// states in order.
func searchOffsets() (off [nStates]uint32, ok bool) {
	var set [nStates]bool
	fits := func() bool {
		for b := 0; b < 256; b++ {
			var val, mask uint64
			for s := 0; s < nStates; s++ {
				n := next(s, byte(b))
				if !set[s] || !set[n] {
					continue
				}
				v := uint64(off[n]) << off[s]
				if v>>32 != 0 {
					return false // the field is cut off at bit 32
				}
				m := uint64(31) << off[s] & 0xFFFFFFFF
				if (val^v)&mask&m != 0 {
					return false
				}
				val |= v
				mask |= m
			}
		}
		return true
	}
	var try func(s int) bool
	try = func(s int) bool {
		if s == nStates {
			return true
		}
	next:
		for o := uint32(0); o < 32; o++ {
			for p := 0; p < s; p++ {
				if off[p] == o {
					continue next
				}
			}
			off[s], set[s] = o, true
			if fits() && try(s+1) {
				return true
			}
			set[s] = false
		}
		return false
	}
	return off, try(0)
}

func check(t *testing.T, p []byte) {
	t.Helper()
	want := utf8.Valid(p)
	for _, v := range validators {
		if got := v.valid(p); got != want {
			t.Fatalf("%s(%x) = %v, want %v", v.name, p, got, want)
		}
	}
}

func TestRandom(t *testing.T) {
	r := rand.New(rand.NewPCG(1, 2))
	valid := [][]byte{[]byte("a"), []byte("é"), []byte("世"), []byte("😀")}
	invalid := [][]byte{{0x80}, {0xC0}, {0xE0, 0x80}, {0xED, 0xA0, 0x80}, {0xF4, 0x90}, {0xF0}, {0xFF}}
	for range 200000 {
		var p []byte
		for range r.IntN(160) {
			if r.IntN(10) == 0 {
				p = append(p, invalid[r.IntN(len(invalid))]...)
			} else {
				p = append(p, valid[r.IntN(len(valid))]...)
			}
		}
		check(t, p)
	}
}

func FuzzValid(f *testing.F) {
	for _, in := range inputs() {
		f.Add(in[:200])
	}
	f.Add([]byte{0xED, 0xA0, 0x80})
	f.Fuzz(check)
}

var sink bool

func inputs() map[string][]byte {
	return map[string][]byte{
		"ascii":   bytes.Repeat([]byte("hello world, the quick brown fox. "), 2000),
		"chinese": []byte(strings.Repeat("你好世界，这是一个测试文本。中文字符串验证。", 1000)),
		"mixed":   []byte(strings.Repeat("Hello wörld — naïve café 😀 日本語 text. ", 1000)),
		"latin":   []byte(strings.Repeat("Привет мир, это тестовый текст. ", 1000)),
		// Mostly ASCII, with one "é" about every 110 bytes.
		"english": []byte(strings.Repeat(strings.Repeat("The quick brown fox jumps. ", 4)+"café ", 1000)),
	}
}

func BenchmarkValid(b *testing.B) {
	all := append([]struct {
		name  string
		valid func([]byte) bool
	}{{"std", utf8.Valid}}, validators...)
	for name, in := range inputs() {
		for _, v := range all {
			b.Run(name+"/"+v.name, func(b *testing.B) {
				b.SetBytes(int64(len(in)))
				for b.Loop() {
					sink = v.valid(in)
				}
			})
		}
	}
}

func BenchmarkSmall(b *testing.B) {
	for _, s := range []string{"hello", "naïve café", "日本語テキスト", "an ordinary ascii identifier_name"} {
		in := []byte(s)
		for _, v := range []struct {
			name  string
			valid func([]byte) bool
		}{{"std", utf8.Valid}, {"dfa3", Valid3}} {
			b.Run(v.name+"/"+string(rune('0'+len(in)/10)), func(b *testing.B) {
				for b.Loop() {
					sink = v.valid(in)
				}
			})
		}
	}
}

// TestLong puts one error at different positions of a long input, including
// past the point where Lookup starts checking for errors early (64 KiB).
func TestLong(t *testing.T) {
	base := []byte(strings.Repeat("aé世😀", 10000)) // 100 KB
	check(t, base)
	for _, at := range []int{0, 1, 63, 64, 65, 1 << 16, 1<<16 + 63, len(base) - 70, len(base) - 3, len(base) - 1} {
		for _, bad := range [][]byte{{0xFF}, {0x80}, {0xE0}, {0xF4, 0x90}} {
			p := append([]byte(nil), base...)
			copy(p[at:], bad)
			check(t, p)
			check(t, p[:at+1])
		}
	}
}
