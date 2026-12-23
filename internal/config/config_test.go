package config

import (
	"testing"
	"time"
)

func TestGetEnv(t *testing.T) {
	t.Setenv("TEST_STR_KEY", "custom")
	if got := GetEnv("TEST_STR_KEY", "fallback"); got != "custom" {
		t.Fatalf("GetEnv() = %q, want custom", got)
	}
	t.Setenv("TEST_STR_EMPTY", "")
	if got := GetEnv("TEST_STR_EMPTY", "fallback"); got != "fallback" {
		t.Fatalf("GetEnv() = %q, want fallback", got)
	}
}

func TestGetEnvIntAndNonNegativeInt(t *testing.T) {
	cases := []struct {
		name           string
		raw            string
		wantPositive   int
		wantNonNeg     int
	}{
		{name: "valid positive", raw: "42", wantPositive: 42, wantNonNeg: 42},
		{name: "zero allowed only for non-negative", raw: "0", wantPositive: 10, wantNonNeg: 0},
		{name: "negative falls back", raw: "-5", wantPositive: 10, wantNonNeg: 10},
		{name: "non-numeric falls back", raw: "abc", wantPositive: 10, wantNonNeg: 10},
		{name: "empty falls back", raw: "", wantPositive: 10, wantNonNeg: 10},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("TEST_INT_KEY", tc.raw)
			if got := GetEnvInt("TEST_INT_KEY", 10); got != tc.wantPositive {
				t.Fatalf("GetEnvInt() = %d, want %d", got, tc.wantPositive)
			}
			if got := GetEnvNonNegativeInt("TEST_INT_KEY", 10); got != tc.wantNonNeg {
				t.Fatalf("GetEnvNonNegativeInt() = %d, want %d", got, tc.wantNonNeg)
			}
		})
	}
}

func TestGetEnvFloats(t *testing.T) {
	t.Setenv("TEST_F32_OK", "0.35")
	if got := GetEnvFloat32("TEST_F32_OK", 0.1); got != float32(0.35) {
		t.Fatalf("GetEnvFloat32() = %v, want 0.35", got)
	}
	t.Setenv("TEST_F32_BAD", "nope")
	if got := GetEnvFloat32("TEST_F32_BAD", 0.15); got != float32(0.15) {
		t.Fatalf("GetEnvFloat32() = %v, want 0.15", got)
	}

	t.Setenv("TEST_F64_OK", "1.25")
	if got := GetEnvFloat64("TEST_F64_OK", 0.5); got != 1.25 {
		t.Fatalf("GetEnvFloat64() = %v, want 1.25", got)
	}
	t.Setenv("TEST_F64_BAD", "nan-str")
	if got := GetEnvFloat64("TEST_F64_BAD", 0.5); got != 0.5 {
		t.Fatalf("GetEnvFloat64() = %v, want 0.5", got)
	}
}

func TestGetEnvDuration(t *testing.T) {
	cases := []struct {
		name string
		raw  string
		want time.Duration
	}{
		{name: "valid duration", raw: "45s", want: 45 * time.Second},
		{name: "zero duration falls back", raw: "0s", want: 5 * time.Second},
		{name: "negative duration falls back", raw: "-3s", want: 5 * time.Second},
		{name: "invalid string falls back", raw: "invalid", want: 5 * time.Second},
		{name: "empty falls back", raw: "", want: 5 * time.Second},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("TEST_DUR_KEY", tc.raw)
			if got := GetEnvDuration("TEST_DUR_KEY", 5*time.Second); got != tc.want {
				t.Fatalf("GetEnvDuration() = %v, want %v", got, tc.want)
			}
		})
	}
}

func TestGetEnvBool(t *testing.T) {
	cases := []struct {
		name     string
		raw      string
		fallback bool
		want     bool
	}{
		{name: "true overrides false", raw: "true", fallback: false, want: true},
		{name: "false overrides true", raw: "false", fallback: true, want: false},
		{name: "invalid falls back", raw: "maybe", fallback: true, want: true},
		{name: "empty falls back", raw: "", fallback: false, want: false},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("TEST_BOOL_KEY", tc.raw)
			if got := GetEnvBool("TEST_BOOL_KEY", tc.fallback); got != tc.want {
				t.Fatalf("GetEnvBool() = %v, want %v", got, tc.want)
			}
		})
	}
}
