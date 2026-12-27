package session

// InternetClosed says whether the protection keeps the internet closed now, or may, for whatever would go beside the
// VPN. killSwitch is the setting: "off", "while" or "always". "always" lets nothing go beside it, connected or not.
func (s Status) InternetClosed(killSwitch string) bool {
	switch {
	case killSwitch == "always", s.State == "blocked", s.PerhapsClosed:
		return true
	case s.State == "connecting" || s.State == "reconnecting": // the network may be held for the attempt
		return killSwitch != "off"
	}
	return false
}
