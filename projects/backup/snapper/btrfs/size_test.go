package btrfs

import (
	"testing"
	"unsafe"
)

func TestSizes(t *testing.T) {
	if s := unsafe.Sizeof(volArgs{}); s != 4096 {
		t.Fatalf("volArgs is %d bytes", s)
	}
	if s := unsafe.Sizeof(volArgsV2{}); s != 4096 {
		t.Fatalf("volArgsV2 is %d bytes", s)
	}
}
