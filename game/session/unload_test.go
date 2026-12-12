package session

// Exercise the production teardown without requiring the fuse in the socket.
func (s *Session) ForceUnloadSluiceForTest() error { return s.unloadSluice() }
