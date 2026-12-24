package auth

import "time"

// Dir is the data folder, for tests.
func (s *Service) Dir() string { return s.dir }

// Now is the service's clock, for tests.
func (s *Service) Now() time.Time { return s.clock() }

// As returns a live session of the user, to act with.
func (s *Service) As(username string) Session {
	s.write.Lock()
	defer s.write.Unlock()
	s.mu.Lock()
	for key, sess := range s.sessions {
		if sess.username == username {
			if live, ok := s.lookup(key); ok {
				s.mu.Unlock()
				return live
			}
		}
	}
	s.mu.Unlock()
	_, sess, err := s.startSession(username)
	if err != nil {
		panic(err)
	}
	return sess
}

// Track lowers the number of usernames the limiter can hold.
func (s *Service) Track(max int) { s.limits.max = max }
