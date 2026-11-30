//go:build go1.28 && goexperiment.simdstable

package utf8dfa

import "simd/archsimd"

var haveSIMD = archsimd.X86.AVX()

// hi4 returns the high nibble of every byte. x86 has no byte shifts, so shift
// 16-bit lanes and mask, as simdutf does.
func hi4(x archsimd.Uint8x16) archsimd.Uint8x16 {
	return x.ReshapeToUint16s().ShiftAllRight(4).ReshapeToUint8s().And(archsimd.BroadcastUint8x16(0x0F))
}
