//go:build !windows

package main

import "fmt"

func main() {
	fmt.Println("SharpPrinterSetup is the Windows app; on a Mac use 'Sharp Printer Setup.app'.")
}
