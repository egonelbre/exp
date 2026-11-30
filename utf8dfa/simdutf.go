// Copyright 2021 The simdutf authors.
// Go port of the UTF-8 validation in simdutf (https://github.com/simdutf/simdutf),
// used under its MIT license:
//
// Permission is hereby granted, free of charge, to any person obtaining a copy of
// this software and associated documentation files (the "Software"), to deal in
// the Software without restriction, including without limitation the rights to
// use, copy, modify, merge, publish, distribute, sublicense, and/or sell copies of
// the Software, and to permit persons to whom the Software is furnished to do so,
// subject to the following conditions:
//
// The above copyright notice and this permission notice shall be included in all
// copies or substantial portions of the Software.
//
// THE SOFTWARE IS PROVIDED "AS IS", WITHOUT WARRANTY OF ANY KIND, EXPRESS OR
// IMPLIED, INCLUDING BUT NOT LIMITED TO THE WARRANTIES OF MERCHANTABILITY, FITNESS
// FOR A PARTICULAR PURPOSE AND NONINFRINGEMENT. IN NO EVENT SHALL THE AUTHORS OR
// COPYRIGHT HOLDERS BE LIABLE FOR ANY CLAIM, DAMAGES OR OTHER LIABILITY, WHETHER
// IN AN ACTION OF CONTRACT, TORT OR OTHERWISE, ARISING FROM, OUT OF OR IN
// CONNECTION WITH THE SOFTWARE OR THE USE OR OTHER DEALINGS IN THE SOFTWARE.

//go:build go1.28 && goexperiment.simdstable && (arm64 || amd64)

package utf8dfa

import "simd/archsimd"

// The tables of check_special_cases.
const (
	tooShort     = 1 << 0 // 11______ 0_______, 11______ 11______
	tooLong      = 1 << 1 // 0_______ 10______
	overlong3    = 1 << 2 // 11100000 100_____
	tooLarge     = 1 << 3 // 11110100 1001____, ...
	surrogate    = 1 << 4 // 11101101 101_____
	overlong2    = 1 << 5 // 1100000_ 10______
	tooLarge1000 = 1 << 6 // 11110101 1000____, ...
	overlong4    = 1 << 6 // 11110000 1000____
	twoConts     = 1 << 7 // 10______ 10______
	carry        = tooShort | tooLong | twoConts
)

var byte1HighTable = [16]uint8{
	// 0_______ ________ <ASCII in byte 1>
	tooLong, tooLong, tooLong, tooLong, tooLong, tooLong, tooLong, tooLong,
	// 10______ ________ <continuation in byte 1>
	twoConts, twoConts, twoConts, twoConts,
	// 1100____ ________ <two byte lead in byte 1>
	tooShort | overlong2,
	// 1101____ ________ <two byte lead in byte 1>
	tooShort,
	// 1110____ ________ <three byte lead in byte 1>
	tooShort | overlong3 | surrogate,
	// 1111____ ________ <four+ byte lead in byte 1>
	tooShort | tooLarge | tooLarge1000 | overlong4,
}

var byte1LowTable = [16]uint8{
	// ____0000 ________
	carry | overlong3 | overlong2 | overlong4,
	// ____0001 ________
	carry | overlong2,
	// ____001_ ________
	carry, carry,
	// ____0100 ________
	carry | tooLarge,
	// ____0101 ________
	carry | tooLarge | tooLarge1000,
	// ____011_ ________
	carry | tooLarge | tooLarge1000,
	carry | tooLarge | tooLarge1000,
	// ____1___ ________
	carry | tooLarge | tooLarge1000,
	carry | tooLarge | tooLarge1000,
	carry | tooLarge | tooLarge1000,
	carry | tooLarge | tooLarge1000,
	carry | tooLarge | tooLarge1000,
	// ____1101 ________
	carry | tooLarge | tooLarge1000 | surrogate,
	carry | tooLarge | tooLarge1000,
	carry | tooLarge | tooLarge1000,
}

var byte2HighTable = [16]uint8{
	// ________ 0_______ <ASCII in byte 2>
	tooShort, tooShort, tooShort, tooShort, tooShort, tooShort, tooShort, tooShort,
	// ________ 1000____
	tooLong | overlong2 | twoConts | overlong3 | tooLarge1000 | overlong4,
	// ________ 1001____
	tooLong | overlong2 | twoConts | overlong3 | tooLarge,
	// ________ 101_____
	tooLong | overlong2 | twoConts | surrogate | tooLarge,
	tooLong | overlong2 | twoConts | surrogate | tooLarge,
	// ________ 11______
	tooShort, tooShort, tooShort, tooShort,
}

var maxValueTable = [16]uint8{
	255, 255, 255, 255, 255, 255, 255, 255,
	255, 255, 255, 255, 255,
	0b11110000 - 1, 0b11100000 - 1, 0b11000000 - 1,
}

// Lookup reports whether p is valid UTF-8, using the "lookup" algorithm of
// simdutf (src/generic/utf8_validation/utf8_lookup4_algorithm.h), described in
// John Keiser and Daniel Lemire, "Validating UTF-8 In Less Than One
// Instruction Per Byte", Software: Practice and Experience 51(5), 2021.
//
// Each byte is classified together with the byte before it by three 16-entry
// table lookups (high and low nibble of the previous byte, high nibble of the
// current byte); ANDing them leaves a bit set only for an invalid pair. A
// separate check makes sure the third and fourth bytes of 3- and 4-byte
// sequences are continuation bytes.
func Lookup(p []byte) bool {
	if !haveSIMD {
		return V32x2(p)
	}

	byte1High := archsimd.LoadUint8x16Array(&byte1HighTable)
	byte1Low := archsimd.LoadUint8x16Array(&byte1LowTable)
	byte2High := archsimd.LoadUint8x16Array(&byte2HighTable)
	maxValue := archsimd.LoadUint8x16Array(&maxValueTable)
	low4 := archsimd.BroadcastUint8x16(0x0F)
	third := archsimd.BroadcastUint8x16(0b11100000 - 0x80)
	fourth := archsimd.BroadcastUint8x16(0b11110000 - 0x80)
	high := archsimd.BroadcastUint8x16(0x80)

	var errs, prevInput, prevIncomplete archsimd.Uint8x16

	// check returns the errors in input, given the 16 bytes before it.
	check := func(input, prevInput archsimd.Uint8x16) archsimd.Uint8x16 {
		// check_special_cases
		prev1 := prevInput.ConcatWindow(input, 16-1)
		sc := byte1High.LookupOrZero(hi4(prev1)).
			And(byte1Low.LookupOrZero(prev1.And(low4))).
			And(byte2High.LookupOrZero(hi4(input)))
		// check_multibyte_lengths: after a 3-byte lead (two bytes back) or a
		// 4-byte lead (three bytes back), the byte must be a continuation.
		// Saturating subtraction leaves bit 7 set exactly for bytes
		// >= 0b11100000 and >= 0b11110000.
		prev2 := prevInput.ConcatWindow(input, 16-2)
		prev3 := prevInput.ConcatWindow(input, 16-3)
		must23 := prev2.SubSaturated(third).Xor(prev3.SubSaturated(fourth)).And(high)
		return must23.Xor(sc)
	}

	// check_next_input over 64-byte blocks.
	block := func(q []byte) bool {
		q = q[:64]
		in0 := archsimd.LoadUint8x16(q[0:16])
		in1 := archsimd.LoadUint8x16(q[16:32])
		in2 := archsimd.LoadUint8x16(q[32:48])
		in3 := archsimd.LoadUint8x16(q[48:64])
		if in0.Or(in1).Or(in2).Or(in3).ReduceMax() < 0x80 {
			errs = errs.Or(prevIncomplete)
			return true
		}
		errs = errs.Or(check(in0, prevInput))
		errs = errs.Or(check(in1, in0))
		errs = errs.Or(check(in2, in1))
		errs = errs.Or(check(in3, in2))
		prevIncomplete = in3.SubSaturated(maxValue)
		prevInput = in3
		return false
	}

	n := len(p) &^ 63
	nextCheck := 1024 * 64
	for i := 0; i < n; i += 64 {
		if !block(p[i:]) && i >= nextCheck {
			// Like simdutf, stop early on errors every 1024 non-ASCII blocks.
			if errs.ReduceMax() != 0 {
				return false
			}
			nextCheck = i + 1024*64
		}
	}
	if n < len(p) {
		// The remainder, padded with zeros (ASCII).
		var buf [64]byte
		copy(buf[:], p[n:])
		block(buf[:])
	}
	// check_eof
	errs = errs.Or(prevIncomplete)
	return errs.ReduceMax() == 0
}

// Hybrid is Lookup with a cheaper end and no early exit:
//   - inputs shorter than 16 bytes use the scalar DFA (Valid1);
//   - the bytes after the last 64-byte block are checked 16 at a time,
//     skipping ASCII chunks, and the last partial chunk is checked as the
//     last 16 bytes of the input, as in simdutf's check_remainder, instead of
//     being copied to a zero-padded block;
//   - there is no periodic early exit on errors, so invalid input is always
//     read to the end.
func Hybrid(p []byte) bool {
	if len(p) < 16 {
		return Valid1(p)
	}
	if !haveSIMD {
		return V32x2(p)
	}

	byte1High := archsimd.LoadUint8x16Array(&byte1HighTable)
	byte1Low := archsimd.LoadUint8x16Array(&byte1LowTable)
	byte2High := archsimd.LoadUint8x16Array(&byte2HighTable)
	maxValue := archsimd.LoadUint8x16Array(&maxValueTable)
	low4 := archsimd.BroadcastUint8x16(0x0F)
	third := archsimd.BroadcastUint8x16(0b11100000 - 0x80)
	fourth := archsimd.BroadcastUint8x16(0b11110000 - 0x80)
	high := archsimd.BroadcastUint8x16(0x80)

	var errs, prevInput, prevIncomplete archsimd.Uint8x16

	// check is the same as in Lookup.
	check := func(input, prevInput archsimd.Uint8x16) archsimd.Uint8x16 {
		prev1 := prevInput.ConcatWindow(input, 16-1)
		sc := byte1High.LookupOrZero(hi4(prev1)).
			And(byte1Low.LookupOrZero(prev1.And(low4))).
			And(byte2High.LookupOrZero(hi4(input)))
		prev2 := prevInput.ConcatWindow(input, 16-2)
		prev3 := prevInput.ConcatWindow(input, 16-3)
		must23 := prev2.SubSaturated(third).Xor(prev3.SubSaturated(fourth)).And(high)
		return must23.Xor(sc)
	}

	n := len(p) &^ 63
	for i := 0; i < n; i += 64 {
		q := (*[64]byte)(p[i : i+64])
		in0 := archsimd.LoadUint8x16(q[0:16])
		in1 := archsimd.LoadUint8x16(q[16:32])
		in2 := archsimd.LoadUint8x16(q[32:48])
		in3 := archsimd.LoadUint8x16(q[48:64])
		if in0.Or(in1).Or(in2).Or(in3).ReduceMax() < 0x80 {
			errs = errs.Or(prevIncomplete)
			continue
		}
		errs = errs.Or(check(in0, prevInput))
		errs = errs.Or(check(in1, in0))
		errs = errs.Or(check(in2, in1))
		errs = errs.Or(check(in3, in2))
		prevIncomplete = in3.SubSaturated(maxValue)
		prevInput = in3
	}

	// The remainder in 16-byte chunks, skipping ASCII chunks.
	in := prevInput
	i := n
	for ; i+16 <= len(p); i += 16 {
		cur := archsimd.LoadUint8x16(p[i : i+16])
		if cur.ReduceMax() < 0x80 {
			errs = errs.Or(prevIncomplete)
			prevIncomplete = archsimd.Uint8x16{}
		} else {
			errs = errs.Or(check(cur, in))
			prevIncomplete = cur.SubSaturated(maxValue)
		}
		in = cur
	}
	if i < len(p) {
		// The last partial chunk. When possible, check the last 16 bytes
		// instead: the bytes that were already checked are checked again with
		// the same preceding bytes, so they give the same result.
		var cur archsimd.Uint8x16
		if len(p) >= 32 {
			cur = archsimd.LoadUint8x16(p[len(p)-16:])
			in = archsimd.LoadUint8x16(p[len(p)-32 : len(p)-16])
		} else {
			cur, _ = archsimd.LoadUint8x16Part(p[i:])
		}
		errs = errs.Or(check(cur, in))
		prevIncomplete = cur.SubSaturated(maxValue)
	}
	errs = errs.Or(prevIncomplete)
	return errs.ReduceMax() == 0
}
