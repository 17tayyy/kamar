package remote

// Brains is where a server keeps its brain.
type Brains interface {
	// Auth returns the brain a token opens and whose token it is, or a zero Session when it opens none.
	Auth(token string) (Session, error)
}

// Session is a token's way into a brain: the brain's store and the token's name.
type Session struct {
	Store   *Store
	Machine string
}

// Who names the token for logs.
func (s Session) Who() string { return s.Machine }

func (s *Store) Auth(token string) (Session, error) {
	machine, err := s.Machine(token)
	if err != nil || machine == "" {
		return Session{}, err
	}
	return Session{Store: s, Machine: machine}, nil
}
