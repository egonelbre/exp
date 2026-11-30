//go:build go1.28 && goexperiment.simdstable

package utf8dfa

import "simd/archsimd"

const haveSIMD = true

// hi4 returns the high nibble of every byte.
func hi4(x archsimd.Uint8x16) archsimd.Uint8x16 { return x.ShiftAllRight(4) }
