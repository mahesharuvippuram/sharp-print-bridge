package dnssd

import (
	"testing"

	"sharpbridge/internal/config"
)

func TestTXT(t *testing.T) {
	got := map[string]bool{}
	cfg := config.Default()
	cfg.Hostname = "PRINTPC"
	for _, kv := range TXT(cfg, "urn:uuid:1234-abcd") {
		got[kv] = true
	}
	for _, want := range []string{
		"txtvers=1", "qtotal=1", "rp=ipp/print", "ty=Sharp AR-6020D",
		"product=(Sharp AR-6020D)", "pdl=application/pdf", "Color=F", "Duplex=T",
		"UUID=1234-abcd", "note=Shared from PRINTPC", "bridge=sharp-print-bridge", "kind=document",
		"PaperMax=tabloid-A3",
	} {
		if !got[want] {
			t.Errorf("missing %q in %v", want, got)
		}
	}
	for kv := range got {
		if len(kv) >= 2 && kv[:4] == "URF=" {
			t.Errorf("URF must not be advertised (Task 3 gate: PDF only): %q", kv)
		}
	}
}

func TestRegisterNoopOffWindows(t *testing.T) {
	stop, err := Register(config.Default(), "urn:uuid:x")
	if err != nil || stop == nil {
		t.Fatalf("err=%v stop nil=%v", err, stop == nil)
	}
	stop()
}
