package engine

// ForgetNames drops the servers' addresses that a held network is answered from. A network with a sign-in page may have
// given its own address for each of them, and after the sign-in the VPN would go on asking there.
func (r *Real) ForgetNames() {
	r.mu.Lock()
	defer r.mu.Unlock()
	clear(r.resolved)
}
