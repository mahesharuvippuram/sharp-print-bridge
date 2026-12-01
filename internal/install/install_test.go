package install

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

func TestFirewallAddArgs(t *testing.T) {
	want := []string{"advfirewall", "firewall", "add", "rule", "name=SharpBridge IPP", "dir=in", "action=allow", "protocol=TCP", "localport=631", "remoteip=localsubnet", "profile=any"}
	if got := FirewallAddArgs(631); !reflect.DeepEqual(got, want) {
		t.Fatalf("got %q", got)
	}
}

func TestFirewallAddArgsCustomPort(t *testing.T) {
	if got := FirewallAddArgs(8631); got[8] != "localport=8631" {
		t.Fatalf("got %q", got[8])
	}
}

func TestFirewallDeleteArgs(t *testing.T) {
	want := []string{"advfirewall", "firewall", "delete", "rule", "name=SharpBridge IPP"}
	if got := FirewallDeleteArgs(); !reflect.DeepEqual(got, want) {
		t.Fatalf("got %q", got)
	}
}

func TestCleanSpool(t *testing.T) {
	d := t.TempDir()
	for _, n := range []string{"job-1.pdf", "job-22.pdf", "keep.txt"} {
		os.WriteFile(filepath.Join(d, n), []byte("x"), 0o644)
	}
	n, err := CleanSpool(d)
	if err != nil || n != 2 {
		t.Fatalf("n=%d err=%v", n, err)
	}
	if _, err := os.Stat(filepath.Join(d, "keep.txt")); err != nil {
		t.Fatal("keep.txt removed")
	}
}

func TestCleanSpoolMissingDir(t *testing.T) {
	if n, err := CleanSpool(filepath.Join(t.TempDir(), "nope")); err != nil || n != 0 {
		t.Fatalf("n=%d err=%v", n, err)
	}
}
