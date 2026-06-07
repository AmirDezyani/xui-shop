package bot

import "testing"

func TestFormatMicroUSDT(t *testing.T) {
	cases := []struct {
		in   int64
		want string
	}{
		{0, "0.000000"},
		{1, "0.000001"},
		{1_000_000, "1.000000"},
		{2_500_004, "2.500004"},
		{12_345_678_901, "12345.678901"},
	}
	for _, tc := range cases {
		if got := formatMicroUSDT(tc.in); got != tc.want {
			t.Errorf("formatMicroUSDT(%d) = %q, want %q", tc.in, got, tc.want)
		}
	}
}

func TestParseTrailingID(t *testing.T) {
	cases := []struct {
		data, prefix string
		want         int64
		ok           bool
	}{
		{"buy:p:42", "buy:p:", 42, true},
		{"buy:r:1000000", "buy:r:", 1_000_000, true},
		{"buy:p:abc", "buy:p:", 0, false},
		{"menu:trial", "buy:p:", 0, false},
		{"buy:p:", "buy:p:", 0, false}, // empty ID
	}
	for _, tc := range cases {
		got, ok := parseTrailingID(tc.data, tc.prefix)
		if got != tc.want || ok != tc.ok {
			t.Errorf("parseTrailingID(%q,%q) = (%d,%v), want (%d,%v)", tc.data, tc.prefix, got, ok, tc.want, tc.ok)
		}
	}
}
