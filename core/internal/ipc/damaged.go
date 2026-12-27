package ipc

// damagedState answers damaged.get and damaged.seen: what the person has not been told yet of files that the service
// found damaged when it started.
type damagedState struct {
	Settings bool   `json:"settings"`
	Routes   string `json:"routes"` // "all", "part" or ""
	Subs     bool   `json:"subs"`
}

func (s *Server) damaged() damagedState {
	var state damagedState
	if s.Settings != nil {
		state.Settings = s.Settings.Lost() != ""
	}
	if s.Geo != nil {
		state.Routes = s.Geo.Lost()
	}
	if s.Subs != nil {
		state.Subs = s.Subs.Lost() != ""
	}
	return state
}

func (s *Server) damagedSeen(file string) *RPCError {
	var seen func() error
	switch file {
	case "settings":
		if s.Settings != nil {
			seen = s.Settings.LossSeen
		}
	case "routes":
		if s.Geo != nil {
			seen = s.Geo.LossSeen
		}
	case "subs":
		if s.Subs != nil {
			seen = s.Subs.LossSeen
		}
	default:
		return badParams()
	}
	if seen == nil {
		return &RPCError{Code: "service_error", Message: "the store is unavailable"}
	}
	if seen() != nil {
		return &RPCError{Code: "service_error", Message: "it could not be saved"}
	}
	return nil
}
