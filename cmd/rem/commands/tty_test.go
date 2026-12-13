package commands

import (
	"os"
	"testing"
)

func TestIsTTYFile(t *testing.T) {
	devNull, err := os.Open(os.DevNull)
	if err != nil {
		t.Fatal(err)
	}
	defer devNull.Close()
	if isTTYFile(devNull) {
		t.Errorf("isTTYFile(%s) = true, want false: it is a character device but not a terminal", os.DevNull)
	}

	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	defer w.Close()
	if isTTYFile(r) {
		t.Error("isTTYFile(pipe) = true, want false")
	}
}
