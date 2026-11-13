package main

import (
	"bytes"
	"testing"
)

func TestVersion(t *testing.T) {
	var out, errOut bytes.Buffer
	if code := run([]string{"version"}, &out, &errOut); code != 0 || out.String() != "kamar dev\n" {
		t.Errorf("run(version) = %d, %q", code, out.String())
	}
	if code := run(nil, &out, &errOut); code != 2 || errOut.Len() == 0 {
		t.Errorf("run() = %d, %q", code, errOut.String())
	}
}
