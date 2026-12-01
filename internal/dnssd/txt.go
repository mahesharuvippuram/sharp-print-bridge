// Package dnssd advertises the bridge as an IPP printer over Bonjour/mDNS.
package dnssd

import (
	"strings"

	"sharpbridge/internal/config"
)

// ServiceType is the DNS-SD type the bridge registers under.
const ServiceType = "_ipp._tcp.local"

// TXT returns the IPP Everywhere / AirPrint TXT record entries as key=value.
// URF is deliberately absent: the bridge accepts PDF only.
func TXT(cfg config.Config, uuid string) []string {
	return []string{
		"txtvers=1",
		"qtotal=1",
		"rp=ipp/print",
		"ty=" + cfg.AdvertisedName,
		"product=(" + cfg.AdvertisedName + ")",
		"note=" + cfg.DisplayLocation(),
		"bridge=sharp-print-bridge", // lets the setup apps find this bridge
		"pdl=application/pdf",
		"Color=F",
		"Duplex=T",
		"PaperMax=tabloid-A3",
		"kind=document",
		"UUID=" + strings.TrimPrefix(uuid, "urn:uuid:"),
	}
}
