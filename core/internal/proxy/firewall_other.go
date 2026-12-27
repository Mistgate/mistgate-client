//go:build !windows

package proxy

// FirewallRule: only Windows has the rule.
func FirewallRule([]int) error { return nil }
