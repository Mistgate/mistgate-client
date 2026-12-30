//go:build !windows

package proxy

import "context"

// FirewallRule: only Windows has the rule.
func FirewallRule(context.Context, []int) error { return nil }
