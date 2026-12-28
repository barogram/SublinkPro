package restoremode

import "testing"

func TestEnabledParsesSupportedValues(t *testing.T) {
	for _, tc := range []struct {
		value string
		want  bool
	}{
		{"", false},
		{"0", false},
		{"false", false},
		{"no", false},
		{"off", false},
		{"random", false},
		{"1", true},
		{"true", true},
		{"TRUE", true},
		{" True ", true},
		{"yes", true},
		{"YES", true},
		{"on", true},
		{"On", true},
	} {
		t.Run(tc.value, func(t *testing.T) {
			t.Setenv(EnvName, tc.value)
			if got := Enabled(); got != tc.want {
				t.Fatalf("Enabled() with %q = %v, want %v", tc.value, got, tc.want)
			}
		})
	}
}
