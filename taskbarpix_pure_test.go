package main

import "testing"

// SelectObject returns HGDI_ERROR = (HGDIOBJ)-1 on failure. That is
// 0xFFFFFFFF only on 32-bit systems; on amd64 it is all bits set. The old
// check against 0xFFFFFFFF missed the failure and let the sampler read an
// untouched DIB (all zeros => "confidently dark").
func TestSelectObjectFailed(t *testing.T) {
	if !selectObjectFailed(0) {
		t.Error("NULL handle must be treated as a SelectObject failure")
	}
	if !selectObjectFailed(^uintptr(0)) {
		t.Error("all-bits-set HGDI_ERROR must be treated as a SelectObject failure")
	}
	if selectObjectFailed(1) {
		t.Error("a normal handle value must not be a SelectObject failure")
	}
	if ^uintptr(0) != 0xFFFFFFFF && selectObjectFailed(0xFFFFFFFF) {
		// On 64-bit, 0xFFFFFFFF is not the -1 sentinel. Treating it as an
		// error would reject a perfectly plausible handle value.
		t.Error("0xFFFFFFFF must not be the failure sentinel on 64-bit")
	}
}

func TestPlausibleTaskbarRect(t *testing.T) {
	cases := []struct {
		w, h int32
		want bool
	}{
		{50, 10, true},
		{16384, 300, true},
		{1920, 40, true},
		{49, 10, false},
		{50, 9, false},
		{50, 301, false},
		{16385, 10, false},
		{-10, 40, false},
		{1920, -40, false},
		{0, 0, false},
	}
	for _, c := range cases {
		if got := plausibleTaskbarRect(c.w, c.h); got != c.want {
			t.Errorf("plausibleTaskbarRect(%d,%d) = %v, want %v", c.w, c.h, got, c.want)
		}
	}
}
