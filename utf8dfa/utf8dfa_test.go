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
