//go:build windows && livefw

package firewall

import "errors"

// Refuse makes every change of the rules from now on fail at its end, after Windows has taken all of it.
func Refuse(yes bool) {
	wfpSessionMu.Lock()
	defer wfpSessionMu.Unlock()
	refuse = nil
	if yes {
		refuse = func() error { return errors.New("refused by the live check") }
	}
}

// Silence makes Closes unsure of rules that close.
func Silence(yes bool) {
	wfpSessionMu.Lock()
	defer wfpSessionMu.Unlock()
	silent = yes
}
