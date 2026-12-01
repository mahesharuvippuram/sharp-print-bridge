// Package install holds the testable pieces of installing the bridge on Windows.
package install

import "fmt"

const FirewallRuleName = "SharpBridge IPP"

// FirewallAddArgs are the netsh arguments for the inbound IPP rule. It applies
// on every network profile (workgroup PCs are often "Public") but only to
// clients on the local subnet.
func FirewallAddArgs(port int) []string {
	return []string{"advfirewall", "firewall", "add", "rule", "name=" + FirewallRuleName, "dir=in", "action=allow", "protocol=TCP", fmt.Sprintf("localport=%d", port), "remoteip=localsubnet", "profile=any"}
}

func FirewallDeleteArgs() []string {
	return []string{"advfirewall", "firewall", "delete", "rule", "name=" + FirewallRuleName}
}
