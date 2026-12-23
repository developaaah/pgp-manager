package update

import "testing"

func TestVersionLess(t *testing.T) {
	tests := []struct {
		a, b string
		want bool
	}{
		{a: "v1.1.2", b: "v1.1.3", want: true},
		{a: "v1.9.0", b: "v1.10.0", want: true},
		{a: "v1.9.9", b: "v2.0.0", want: true},
		{a: "v1.1.2", b: "v1.1.2", want: false},
		{a: "v1.2.0", b: "v1.1.9", want: false},
		{a: "v1.1.2-3-gabc", b: "v1.1.2", want: false},
		{a: "v1.1.2", b: "", want: false},
	}

	for _, tt := range tests {
		if got := versionLess(tt.a, tt.b); got != tt.want {
			t.Errorf("versionLess(%q, %q) = %v, want %v", tt.a, tt.b, got, tt.want)
		}
	}
}
