package winprint

import (
	"strings"
	"testing"

	"sharpbridge/internal/config"
)

var printers = []WinPrinter{
	{Name: "Microsoft Print to PDF", DriverName: "Microsoft Print To PDF"},
	{Name: "SHARP AR-6020D", DriverName: "SHARP AR-6020D", Shared: true, ShareName: "SharpOffice"},
	{Name: "HP LaserJet", DriverName: "HP Universal", Shared: true, ShareName: "HP"},
}

func TestChooseAutoFindsSharp(t *testing.T) {
	p, err := ChoosePrinter(printers, config.Default())
	if err != nil || p.Name != "SHARP AR-6020D" || p.ShareName != "SharpOffice" {
		t.Fatalf("got %+v, %v", p, err)
	}
}

func TestChooseByDriverName(t *testing.T) {
	list := []WinPrinter{{Name: "Front desk copier", DriverName: "SHARP AR-6020D SPLC"}}
	if p, err := ChoosePrinter(list, config.Default()); err != nil || p.Name != "Front desk copier" {
		t.Fatalf("got %+v, %v", p, err)
	}
}

func TestChooseByShareName(t *testing.T) {
	cfg := config.Default()
	cfg.ShareName = "hp"
	if p, err := ChoosePrinter(printers, cfg); err != nil || p.Name != "HP LaserJet" {
		t.Fatalf("got %+v, %v", p, err)
	}
}

func TestChooseExplicitName(t *testing.T) {
	cfg := config.Default()
	cfg.WindowsPrinter = "HP LaserJet"
	if p, err := ChoosePrinter(printers, cfg); err != nil || p.Name != "HP LaserJet" {
		t.Fatalf("got %+v, %v", p, err)
	}
	cfg.WindowsPrinter = "Nope"
	if _, err := ChoosePrinter(printers, cfg); err == nil || !strings.Contains(err.Error(), "Nope") {
		t.Fatalf("want not-found error, got %v", err)
	}
}

func TestChooseNoneListsPrinters(t *testing.T) {
	_, err := ChoosePrinter(printers[:1], config.Default())
	if err == nil || !strings.Contains(err.Error(), "Microsoft Print to PDF") || !strings.Contains(err.Error(), "windows_printer") {
		t.Fatalf("got %v", err)
	}
}

func TestChooseAmbiguous(t *testing.T) {
	list := []WinPrinter{{Name: "SHARP AR-6020D"}, {Name: "SHARP AR-6020D (Copy 1)"}}
	if _, err := ChoosePrinter(list, config.Default()); err == nil || !strings.Contains(err.Error(), "windows_printer") {
		t.Fatalf("got %v", err)
	}
}

func TestParsePrinters(t *testing.T) {
	got := ParsePrinters([]byte(`[{"Name":"A","DriverName":"D","Shared":true,"ShareName":"S"}]`))
	if len(got) != 1 || got[0].Name != "A" || !got[0].Shared || got[0].ShareName != "S" {
		t.Fatalf("got %+v", got)
	}
	if one := ParsePrinters([]byte(`{"Name":"B"}`)); len(one) != 1 || one[0].Name != "B" {
		t.Fatalf("single: %+v", one)
	}
}
