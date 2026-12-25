package command

import (
	"io"
	"testing"
)

func TestOutputBound(t *testing.T) {
	var out output
	if _, ok := any(&out).(io.ReaderFrom); ok {
		t.Fatal("ReaderFrom bypasses Write limit")
	}
	p := make([]byte, 300000)
	if n, err := out.Write(p); err != nil || n != len(p) || !out.truncated || out.buf.Len() != 256*1024 {
		t.Fatal("output limit")
	}
}
