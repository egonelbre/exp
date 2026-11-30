//go:build go1.28 && goexperiment.simdstable && (arm64 || amd64)

package utf8dfa

func init() {
	validators = append(validators, []struct {
		name  string
		valid func([]byte) bool
	}{
		{"lookup", Lookup},
		{"hybrid", Hybrid},
		{"a32x2", A32x2},
		{"a64x4", A64x4},
	}...)
}
