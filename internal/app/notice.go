package app

import (
	"context"
	"sync"
	"time"
)

// Attention is the icon of GeekTerm in the Dock or on the taskbar.
type Attention interface {
	// Away tells whether the user is working in another program.
	Away() bool
	// Draw makes the icon show that something has happened in the window.
	Draw(window uint)
}

// NoticeService tells of what happens while the user works in another program.
// What happened is not told outside the window, so nothing of it can be seen
// while GeekTerm is locked.
type NoticeService struct {
	c    *Core
	desk Attention

	mu   sync.Mutex
	last map[string]time.Time
}

func NewNoticeService(c *Core, desk Attention) *NoticeService {
	return &NoticeService{c: c, desk: desk, last: map[string]time.Time{}}
}

const noticeSame = 10 * time.Second

// Tell draws attention to the window, if the user wants that and does not look
// at GeekTerm.
func (s *NoticeService) Tell(ctx context.Context, what string) error {
	window, err := caller(ctx)
	if err != nil {
		return err
	}
	return s.tell(ctx, what, window)
}

func (s *NoticeService) tell(ctx context.Context, what string, window uint) error {
	v, err := s.c.DB.Setting(ctx, "preferences")
	if err != nil || !readPreferences(v).Notices || !s.desk.Away() {
		return err
	}
	// Every window tells of what belongs to none of them, such as a schedule.
	s.mu.Lock()
	now := time.Now()
	for k, at := range s.last {
		if now.Sub(at) > noticeSame {
			delete(s.last, k)
		}
	}
	_, told := s.last[what]
	s.last[what] = now
	s.mu.Unlock()
	if !told {
		s.desk.Draw(window)
	}
	return nil
}
