package interpreter

import "sync"

// FSSession is the per-block read-tracking state used by the FS
// provider's tracked-write primitives. Lives in interpreter/ (not
// stdlib/) so the interpreter can own the push/pop semantics — same
// arrangement as capabilityStack. The provider stores hashes/mtimes;
// the interpreter only knows about session scope.
type FSSession struct {
	mu      sync.Mutex
	records map[string]FSSessionRecord
}

// FSSessionRecord captures what the session observed at read time:
// content hash for tamper detection and mtime as a cheap pre-filter.
type FSSessionRecord struct {
	Hash    string
	ModUnix int64
}

func newFSSession() *FSSession {
	return &FSSession{records: make(map[string]FSSessionRecord)}
}

// Record stores the observed (hash, mtime) for path. Overwrites any
// prior record for the same path — a second read of the same file is
// the agent re-establishing freshness.
func (s *FSSession) Record(path, hash string, modUnix int64) {
	s.mu.Lock()
	s.records[path] = FSSessionRecord{Hash: hash, ModUnix: modUnix}
	s.mu.Unlock()
}

// Get returns the stored record for path. The bool reports presence.
func (s *FSSession) Get(path string) (FSSessionRecord, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	r, ok := s.records[path]
	return r, ok
}

// PushFSSession opens a fresh tracker scope and returns it. Nested
// sessions don't inherit parent records.
func (interp *Interpreter) PushFSSession() *FSSession {
	s := newFSSession()
	interp.fsSessionStack = append(interp.fsSessionStack, s)
	return s
}

// PopFSSession closes the most recent session. No-op when empty so
// the FS provider's defer is safe even on early error.
func (interp *Interpreter) PopFSSession() {
	if len(interp.fsSessionStack) == 0 {
		return
	}
	interp.fsSessionStack = interp.fsSessionStack[:len(interp.fsSessionStack)-1]
}

// CurrentFSSession returns the topmost active session or nil when no
// session is open. The FS provider uses nil as the signal that
// tracked writes must be rejected with `fs_no_session`.
func (interp *Interpreter) CurrentFSSession() *FSSession {
	if len(interp.fsSessionStack) == 0 {
		return nil
	}
	return interp.fsSessionStack[len(interp.fsSessionStack)-1]
}
