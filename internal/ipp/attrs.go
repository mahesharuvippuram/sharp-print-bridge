package ipp

import (
	"crypto/sha1"
	"fmt"
	"net/url"
	"time"

	"github.com/OpenPrinting/goipp"
	"sharpbridge/internal/config"
	"sharpbridge/internal/state"
)

// Media is one supported paper size, dimensions in hundredths of a millimetre.
type Media struct {
	Name string
	X, Y int
}

// SupportedMedia lists the sizes the Sharp handles; the first is the default.
var SupportedMedia = []Media{
	{"iso_a4_210x297mm", 21000, 29700},
	{"iso_a3_297x420mm", 29700, 42000},
	{"na_letter_8.5x11in", 21590, 27940},
	{"na_legal_8.5x14in", 21590, 35560},
	{"iso_a5_148x210mm", 14800, 21000},
	{"iso_b5_176x250mm", 17600, 25000},
	{"jis_b4_257x364mm", 25700, 36400},
}

var SupportedSides = []string{"one-sided", "two-sided-long-edge", "two-sided-short-edge"}

var SupportedOps = []goipp.Op{
	goipp.OpPrintJob, goipp.OpValidateJob, goipp.OpCreateJob, goipp.OpSendDocument,
	goipp.OpCancelJob, goipp.OpGetJobAttributes, goipp.OpGetJobs, goipp.OpGetPrinterAttributes,
}

var startTime = time.Now()

func add(a *goipp.Attributes, name string, tag goipp.Tag, vals ...goipp.Value) {
	attr := goipp.Attribute{Name: name}
	for _, v := range vals {
		attr.Values.Add(tag, v)
	}
	a.Add(attr)
}

func kw(ss ...string) []goipp.Value {
	out := make([]goipp.Value, len(ss))
	for i, s := range ss {
		out[i] = goipp.String(s)
	}
	return out
}

func mediaCol(m Media) goipp.Collection {
	var size, col goipp.Attributes
	add(&size, "x-dimension", goipp.TagInteger, goipp.Integer(m.X))
	add(&size, "y-dimension", goipp.TagInteger, goipp.Integer(m.Y))
	col.Add(goipp.MakeAttribute("media-size", goipp.TagBeginCollection, goipp.Collection(size)))
	for _, n := range []string{"media-top-margin", "media-bottom-margin", "media-left-margin", "media-right-margin"} {
		add(&col, n, goipp.TagInteger, goipp.Integer(0))
	}
	return goipp.Collection(col)
}

// PrinterUUID is a stable urn:uuid derived from the advertised name and the
// bridge PC's host name (not the address a client happened to use).
func PrinterUUID(name, host string) string {
	h := sha1.Sum([]byte(name + "|" + host))
	h[6] = h[6]&0x0f | 0x50
	h[8] = h[8]&0x3f | 0x80
	return fmt.Sprintf("urn:uuid:%x-%x-%x-%x-%x", h[0:4], h[4:6], h[6:8], h[8:10], h[10:16])
}

// PrinterAttrs builds the full Get-Printer-Attributes response group.
func PrinterAttrs(cfg config.Config, uri string, st state.PrinterState) goipp.Attributes {
	var a goipp.Attributes
	add(&a, "printer-uri-supported", goipp.TagURI, goipp.String(uri))
	add(&a, "uri-security-supported", goipp.TagKeyword, goipp.String("none"))
	add(&a, "uri-authentication-supported", goipp.TagKeyword, goipp.String("none"))
	add(&a, "printer-name", goipp.TagName, goipp.String(cfg.AdvertisedName))
	add(&a, "printer-info", goipp.TagText, goipp.String(cfg.AdvertisedName))
	add(&a, "printer-location", goipp.TagText, goipp.String(cfg.DisplayLocation()))
	add(&a, "printer-make-and-model", goipp.TagText, goipp.String("Sharp AR-6020D"))
	add(&a, "printer-more-info", goipp.TagURI, goipp.String(moreInfoURL(uri)))
	add(&a, "printer-uuid", goipp.TagURI, goipp.String(PrinterUUID(cfg.AdvertisedName, cfg.Hostname)))

	ps := 3
	switch {
	case st.Stopped:
		ps = 5
	case st.Processing:
		ps = 4
	}
	add(&a, "printer-state", goipp.TagEnum, goipp.Integer(ps))
	reasons := st.Reasons
	if len(reasons) == 0 {
		reasons = []string{"none"}
	}
	add(&a, "printer-state-reasons", goipp.TagKeyword, kw(reasons...)...)
	if st.Message != "" {
		add(&a, "printer-state-message", goipp.TagText, goipp.String(st.Message))
	}
	add(&a, "printer-is-accepting-jobs", goipp.TagBoolean, goipp.Boolean(true))
	add(&a, "queued-job-count", goipp.TagInteger, goipp.Integer(st.QueuedJobs))
	add(&a, "printer-up-time", goipp.TagInteger, goipp.Integer(int32(time.Since(startTime).Seconds())+1))

	add(&a, "ipp-versions-supported", goipp.TagKeyword, kw("1.1", "2.0")...)
	ops := make([]goipp.Value, len(SupportedOps))
	for i, op := range SupportedOps {
		ops[i] = goipp.Integer(op)
	}
	add(&a, "operations-supported", goipp.TagEnum, ops...)
	add(&a, "charset-configured", goipp.TagCharset, goipp.String("utf-8"))
	add(&a, "charset-supported", goipp.TagCharset, goipp.String("utf-8"))
	add(&a, "natural-language-configured", goipp.TagLanguage, goipp.String("en"))
	add(&a, "generated-natural-language-supported", goipp.TagLanguage, goipp.String("en"))
	add(&a, "document-format-default", goipp.TagMimeType, goipp.String("application/pdf"))
	add(&a, "document-format-supported", goipp.TagMimeType, kw("application/pdf", "application/octet-stream")...)
	add(&a, "pdl-override-supported", goipp.TagKeyword, goipp.String("attempted"))
	add(&a, "compression-supported", goipp.TagKeyword, goipp.String("none"))
	add(&a, "multiple-document-jobs-supported", goipp.TagBoolean, goipp.Boolean(false))

	names := make([]string, len(SupportedMedia))
	cols := make([]goipp.Value, len(SupportedMedia))
	for i, m := range SupportedMedia {
		names[i] = m.Name
		cols[i] = mediaCol(m)
	}
	add(&a, "media-supported", goipp.TagKeyword, kw(names...)...)
	add(&a, "media-default", goipp.TagKeyword, goipp.String(names[0]))
	add(&a, "media-ready", goipp.TagKeyword, goipp.String(names[0]))
	add(&a, "media-col-database", goipp.TagBeginCollection, cols...)
	add(&a, "media-col-default", goipp.TagBeginCollection, cols[0])
	add(&a, "media-col-ready", goipp.TagBeginCollection, cols[0])
	add(&a, "media-col-supported", goipp.TagKeyword, kw("media-size", "media-top-margin", "media-bottom-margin", "media-left-margin", "media-right-margin")...)
	add(&a, "media-size-supported", goipp.TagBeginCollection, sizesOnly()...)
	add(&a, "media-top-margin-supported", goipp.TagInteger, goipp.Integer(0))
	add(&a, "media-bottom-margin-supported", goipp.TagInteger, goipp.Integer(0))
	add(&a, "media-left-margin-supported", goipp.TagInteger, goipp.Integer(0))
	add(&a, "media-right-margin-supported", goipp.TagInteger, goipp.Integer(0))

	add(&a, "sides-supported", goipp.TagKeyword, kw(SupportedSides...)...)
	add(&a, "sides-default", goipp.TagKeyword, goipp.String("one-sided"))
	add(&a, "copies-supported", goipp.TagRange, goipp.Range{Lower: 1, Upper: 999})
	add(&a, "copies-default", goipp.TagInteger, goipp.Integer(1))
	add(&a, "color-supported", goipp.TagBoolean, goipp.Boolean(false))
	add(&a, "print-color-mode-supported", goipp.TagKeyword, goipp.String("monochrome"))
	add(&a, "print-color-mode-default", goipp.TagKeyword, goipp.String("monochrome"))
	res := goipp.Resolution{Xres: 600, Yres: 600, Units: goipp.UnitsDpi}
	add(&a, "printer-resolution-supported", goipp.TagResolution, res)
	add(&a, "printer-resolution-default", goipp.TagResolution, res)
	add(&a, "print-quality-supported", goipp.TagEnum, goipp.Integer(4))
	add(&a, "print-quality-default", goipp.TagEnum, goipp.Integer(4))
	add(&a, "job-creation-attributes-supported", goipp.TagKeyword, kw("copies", "media", "media-col", "sides", "print-color-mode", "print-quality", "printer-resolution")...)
	add(&a, "which-jobs-supported", goipp.TagKeyword, kw("completed", "not-completed")...)
	return a
}

// moreInfoURL turns ipp://host:port/ipp/print into http://host:port/ (the status page).
func moreInfoURL(uri string) string {
	u, err := url.Parse(uri)
	if err != nil {
		return uri
	}
	return "http://" + u.Host + "/"
}

func sizesOnly() []goipp.Value {
	out := make([]goipp.Value, len(SupportedMedia))
	for i, m := range SupportedMedia {
		var s goipp.Attributes
		add(&s, "x-dimension", goipp.TagInteger, goipp.Integer(m.X))
		add(&s, "y-dimension", goipp.TagInteger, goipp.Integer(m.Y))
		out[i] = goipp.Collection(s)
	}
	return out
}
