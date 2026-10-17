package interpreter

import (
	"sync"
	"time"

	"github.com/adriangitvitz/yoru/parser"
)

type RestartStrategy int

const (
	OneForOne RestartStrategy = iota
	OneForAll
	RestForOne
)

type ChildSpec struct {
	Name      string
	ActorDecl *parser.ActorDecl
	AgentDecl *parser.AgentDecl
	Args      map[string]Value
}

type childState struct {
	spec       ChildSpec
	ref        *ActorRef
	crashTimes []time.Time
}

type SupervisorConfig struct {
	Strategy      RestartStrategy
	MaxRestarts   int
	WindowSeconds int
}

type Supervisor struct {
	interp   *Interpreter
	config   SupervisorConfig
	children []*childState
	mu       sync.Mutex
	stopped  bool
}

func NewSupervisor(interp *Interpreter, config SupervisorConfig, specs []ChildSpec) *Supervisor {
	children := make([]*childState, len(specs))
	for i, spec := range specs {
		children[i] = &childState{spec: spec}
	}
	return &Supervisor{
		interp:   interp,
		config:   config,
		children: children,
	}
}

func (s *Supervisor) Start() error {
	s.mu.Lock()
	defer s.mu.Unlock()

	for _, child := range s.children {
		child.ref = s.spawnChild(child.spec)
	}
	return nil
}

func (s *Supervisor) spawnChild(spec ChildSpec) *ActorRef {
	if spec.AgentDecl != nil {
		return s.interp.spawnSupervisedAgent(spec.AgentDecl, s.handleCrash)
	}
	return s.interp.spawnSupervisedActor(spec.ActorDecl, spec.Args, s.handleCrash)
}

func (s *Supervisor) handleCrash(ref *ActorRef, reason string) {
	s.mu.Lock()
	defer s.mu.Unlock()

	if s.stopped {
		return
	}

	idx := -1
	for i, child := range s.children {
		if child.ref == ref {
			idx = i
			break
		}
	}
	if idx == -1 {
		return
	}

	now := time.Now()
	child := s.children[idx]
	child.crashTimes = append(child.crashTimes, now)

	windowStart := now.Add(-time.Duration(s.config.WindowSeconds) * time.Second)
	var inWindow []time.Time
	for _, t := range child.crashTimes {
		if !t.Before(windowStart) {
			inWindow = append(inWindow, t)
		}
	}
	child.crashTimes = inWindow

	if len(child.crashTimes) > s.config.MaxRestarts {
		s.stopAll()
		return
	}

	switch s.config.Strategy {
	case OneForOne:
		s.restartChild(idx)
	case OneForAll:
		for i := range s.children {
			s.restartChild(i)
		}
	case RestForOne:
		for i := idx; i < len(s.children); i++ {
			s.restartChild(i)
		}
	}
}

func (s *Supervisor) restartChild(idx int) {
	child := s.children[idx]
	oldRef := child.ref

	select {
	case <-oldRef.Done:
	default:
		close(oldRef.Mailbox)
		<-oldRef.Done
	}

	child.ref = s.spawnChild(child.spec)
}

func (s *Supervisor) Stop() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.stopAll()
}

func (s *Supervisor) stopAll() {
	s.stopped = true
	for _, child := range s.children {
		select {
		case <-child.ref.Done:
		default:
			close(child.ref.Mailbox)
			<-child.ref.Done
		}
	}
}

func (s *Supervisor) Children() []*ActorRef {
	s.mu.Lock()
	defer s.mu.Unlock()
	refs := make([]*ActorRef, len(s.children))
	for i, child := range s.children {
		refs[i] = child.ref
	}
	return refs
}

func (s *Supervisor) AddChild(spec ChildSpec) *ActorRef {
	s.mu.Lock()
	defer s.mu.Unlock()

	ref := s.spawnChild(spec)
	s.children = append(s.children, &childState{spec: spec, ref: ref})
	return ref
}

func (s *Supervisor) RemoveChild(ref *ActorRef) {
	s.mu.Lock()
	defer s.mu.Unlock()

	for i, child := range s.children {
		if child.ref == ref {
			select {
			case <-ref.Done:
			default:
				close(ref.Mailbox)
				<-ref.Done
			}
			s.children = append(s.children[:i], s.children[i+1:]...)
			return
		}
	}
}

func (s *Supervisor) Stopped() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.stopped
}
