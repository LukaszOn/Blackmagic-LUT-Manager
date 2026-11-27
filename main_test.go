package main

import (
	"bytes"
	"context"
	"strings"
	"testing"
)

func TestCLIRejectsWritesAndInvalidArguments(t *testing.T) {
	for _, args := range [][]string{nil, {"apply"}, {"devices", "probe", "--upload"}, {"devices", "probe", "--timeout", "0s"}, {"devices", "probe", "--timeout", "3m"}, {"devices", "probe", "extra"}, {"devices", "read", "--upload"}, {"devices", "read", "--field", "LutData"}, {"devices", "read", "--timeout", "0s"}, {"devices", "read", "--timeout", "3m"}, {"devices", "read", "extra"}} {
		var out, errOut bytes.Buffer
		want := 2
		if len(args) > 0 && args[0] == "apply" {
			want = 5
		}
		if code := run(context.Background(), args, &out, &errOut); code != want || out.Len() != 0 || errOut.Len() == 0 {
			t.Fatalf("%v: code=%d stdout=%q stderr=%q", args, code, out.String(), errOut.String())
		}
	}
}

func TestSerialCLIValidation(t *testing.T) {
	for _, command := range []string{"read", "identity"} {
		for _, suffix := range [][]string{{"--serial", ""}, {"--device", ""}, {"--serial", "A", "--device", "B"}, {"--serial", "A", "--device", ""}, {"--serial", " A"}, {"--serial", "A\nB"}, {"--serial", strings.Repeat("A", 127)}} {
			var out, errOut bytes.Buffer
			if code := run(context.Background(), append([]string{"devices", command}, suffix...), &out, &errOut); code != 2 || out.Len() != 0 {
				t.Fatalf("%s %v: %d %q", command, suffix, code, out.String())
			}
		}
		ctx, cancel := context.WithCancel(context.Background())
		cancel()
		var out, errOut bytes.Buffer
		if code := run(ctx, []string{"devices", command, "--serial", "SERIAL-A"}, &out, &errOut); code != 3 || out.Len() != 0 {
			t.Fatalf("%s: %d %q", command, code, out.String())
		}
	}
}

func TestReadCLIAlreadyCancelled(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	var out, errOut bytes.Buffer
	if code := run(ctx, []string{"devices", "read"}, &out, &errOut); code != 3 || out.Len() != 0 {
		t.Fatalf("code=%d stdout=%q stderr=%q", code, out.String(), errOut.String())
	}
}

func TestCLIAlreadyCancelled(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	var out, errOut bytes.Buffer
	if code := run(ctx, []string{"devices", "probe"}, &out, &errOut); code != 3 {
		t.Fatalf("code=%d stderr=%q", code, errOut.String())
	}
	if out.Len() != 0 {
		t.Fatal("output after cancellation")
	}
}

func TestIdentityCLIRejectsInvalidArguments(t *testing.T) {
	for _, args := range [][]string{{"--upload"}, {"--request", "16"}, {"--timeout", "0s"}, {"--timeout", "3m"}, {"extra"}} {
		var out, errOut bytes.Buffer
		if code := run(context.Background(), append([]string{"devices", "identity"}, args...), &out, &errOut); code != 2 || out.Len() != 0 {
			t.Fatalf("%v: code=%d stdout=%q", args, code, out.String())
		}
	}
}

func TestIdentityCLIAlreadyCancelled(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	var out, errOut bytes.Buffer
	if code := run(ctx, []string{"devices", "identity"}, &out, &errOut); code != 3 || out.Len() != 0 {
		t.Fatalf("code=%d stdout=%q", code, out.String())
	}
}
