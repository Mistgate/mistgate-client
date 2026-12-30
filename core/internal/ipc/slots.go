package ipc

const (
	maxPipeConnections          = 8
	maxUntrustedPipeConnections = maxPipeConnections - 1
)

type pipeConnectionSlots struct {
	active   chan struct{}
	regular  chan struct{}
	reserved chan struct{}
}

type pipeConnectionPermit uint8

const (
	regularPermit pipeConnectionPermit = iota
	reservedPermit
)

func newPipeConnectionSlots() *pipeConnectionSlots {
	return &pipeConnectionSlots{
		active:   make(chan struct{}, maxPipeConnections),
		regular:  make(chan struct{}, maxUntrustedPipeConnections),
		reserved: make(chan struct{}, 1),
	}
}

func (s *pipeConnectionSlots) acquire() (pipeConnectionPermit, bool) {
	select {
	case s.active <- struct{}{}:
	default:
		return 0, false
	}
	select {
	case s.regular <- struct{}{}:
		return regularPermit, true
	default:
		select {
		case s.reserved <- struct{}{}:
			return reservedPermit, true
		default:
			<-s.active
			return 0, false
		}
	}
}

func (s *pipeConnectionSlots) promoteUntrusted(permit pipeConnectionPermit) (pipeConnectionPermit, bool) {
	if permit == regularPermit {
		return permit, true
	}
	select {
	case s.regular <- struct{}{}:
		<-s.reserved
		return regularPermit, true
	default:
		return permit, false
	}
}

func (s *pipeConnectionSlots) releasePermit(permit pipeConnectionPermit) {
	if permit == reservedPermit {
		<-s.reserved
	} else {
		<-s.regular
	}
}

func (s *pipeConnectionSlots) release(permit pipeConnectionPermit, holdsPermit bool) {
	if holdsPermit {
		s.releasePermit(permit)
	}
	<-s.active
}
