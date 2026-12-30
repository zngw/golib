package str

import (
	"math"
	"strings"
	"testing"
)

func TestToStringFloat32(t *testing.T) {
	cases := []struct {
		v    float32
		want string
	}{
		{float32(0.1), "0.1"},
		{float32(1.5), "1.5"},
		{float32(-2.25), "-2.25"},
	}
	for _, c := range cases {
		if got := ToString(c.v); got != c.want {
			t.Fatalf("ToString(%v) = %q, want %q", c.v, got, c.want)
		}
	}
}

func TestRandStringLengths(t *testing.T) {
	if got := RandString(-1); got != "" {
		t.Fatalf("RandString(-1) = %q, want empty", got)
	}
	if got := RandString(0); got != "" {
		t.Fatalf("RandString(0) = %q, want empty", got)
	}
	if got := RandString(32); len(got) != 32 {
		t.Fatalf("len(RandString(32)) = %d", len(got))
	}
}

func TestToStringErrorFallback(t *testing.T) {
	if _, err := ToStringE(make(chan int)); err == nil {
		t.Fatal("ToStringE on chan should return error")
	}
	if got := ToString(make(chan int)); got == "" {
		t.Fatal("ToString should fallback to fmt.Sprint instead of empty string")
	}
}

func TestToBytesCopiesInput(t *testing.T) {
	src := []byte("abc")
	dst := ToBytes(src)
	src[0] = 'x'
	if string(dst) != "abc" {
		t.Fatalf("ToBytes aliased input, got %q", dst)
	}
}

func TestToIntEOverflow(t *testing.T) {
	if _, err := ToIntE(uint64(math.MaxUint64)); err == nil {
		t.Fatal("ToIntE uint64 max should overflow")
	}
	if _, err := ToIntE("99999999999999999999999999"); err == nil {
		t.Fatal("ToIntE huge string should error")
	}
	if _, err := ToIntE(float64(1e30)); err == nil {
		t.Fatal("ToIntE huge float should overflow")
	}
	if _, err := ToIntE(math.NaN()); err == nil {
		t.Fatal("ToIntE NaN should error")
	}
	if v, err := ToIntE("123"); err != nil || v != 123 {
		t.Fatalf("ToIntE(123) = %d,%v", v, err)
	}
	if v := ToInt(uint64(math.MaxUint64)); v != 0 {
		t.Fatalf("ToInt overflow = %d, want 0", v)
	}
}

func TestToInt64EOverflow(t *testing.T) {
	if _, err := ToInt64E(uint64(math.MaxUint64)); err == nil {
		t.Fatal("ToInt64E uint64 max should overflow")
	}
	if _, err := ToInt64E(float64(1e30)); err == nil {
		t.Fatal("ToInt64E huge float should overflow")
	}
	if _, err := ToInt64E(math.Inf(1)); err == nil {
		t.Fatal("ToInt64E Inf should error")
	}
	if v, err := ToInt64E("9223372036854775807"); err != nil || v != math.MaxInt64 {
		t.Fatalf("ToInt64E max = %d,%v", v, err)
	}
	if v := ToInt64("bad"); v != 0 {
		t.Fatalf("ToInt64 bad = %d, want 0", v)
	}
	if got := ToString([]string{"a", "b"}); !strings.Contains(got, `"a"`) {
		t.Fatalf("ToString slice = %q", got)
	}
}
