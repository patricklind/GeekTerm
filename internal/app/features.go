package app

import (
	"context"
	"errors"
	"regexp"
	"slices"
	"sync"
)

// The functions that can be turned off in the settings. One that is off is not
// shown, does nothing by itself and cannot be started, but what was saved with
// it stays. Nothing that protects the user is among them. The interface has
// the same list, in features.ts.

// needs has those that are of no use without another.
var needs = map[string]string{"schedules": "configs", "diagnose": "network"}

// Functions are the names of all of them.
var Functions = []string{"files", "modem", "tftp", "commands", "scripts", "configs", "schedules", "network", "diagnose", "inventory", "scratchpad"}

var (
	errOff    = errors.New("this function is turned off in the settings")
	functionN = regexp.MustCompile(`^[a-z-]{1,32}$`)
	inUse     = map[string]error{
		"files":   errors.New("files are on their way; wait for them or stop them, and then turn off Files"),
		"modem":   errors.New("a file is on its way through a terminal; wait for it or stop it, and then turn the function off"),
		"tftp":    errors.New("the TFTP server is moving a file; wait for it, and then turn the server off"),
		"scripts": errors.New("a script is running or being recorded; stop it first, and then turn off Scripts"),
		"configs": errors.New("a configuration is being read or sent; wait for it or stop it, and then turn off Configurations"),
	}
)

// checkOff lets names through that it does not know: a newer version may have
// saved them, and they would be on again if they were dropped.
func checkOff(list []string) error {
	if len(list) > 100 || slices.ContainsFunc(list, func(s string) bool { return !functionN.MatchString(s) }) {
		return errors.New("unknown function")
	}
	return nil
}

func isOff(list []string, name string) bool {
	return slices.Contains(list, name) || needs[name] != "" && slices.Contains(list, needs[name])
}

// Off tells whether the user has turned a function off.
func (c *Core) Off(name string) bool {
	p := c.prefs.Load()
	return p != nil && isOff(p.Off, name)
}

// on gives the error for one that is off. What starts something checks it
// again when it has made itself known, as it may have been turned off since.
func (c *Core) on(name string) error {
	if c.Off(name) {
		return errOff
	}
	return nil
}

// running holds the services that have something running themselves.
type running struct {
	mu   sync.Mutex
	list []part
}

type part struct {
	name string
	busy func() bool // something that must not be broken off
	stop func()
}

func (c *Core) part(name string, busy func() bool, stop func()) {
	c.parts.mu.Lock()
	defer c.parts.mu.Unlock()
	c.parts.list = append(c.parts.list, part{name, busy, stop})
}

func (c *Core) partsOf(name string) (out []part) {
	c.parts.mu.Lock()
	defer c.parts.mu.Unlock()
	for _, p := range c.parts.list {
		if p.name == name {
			out = append(out, p)
		}
	}
	return
}

// busy tells whether a function is in the middle of something that would leave
// a file or the equipment half done.
func (c *Core) busy(name string) bool {
	switch name {
	case "files":
		return c.Files.Busy()
	case "scripts":
		return c.Scripts.Busy("script.") || c.Engine.Recording()
	case "configs":
		return c.Scripts.Busy("config.")
	}
	return slices.ContainsFunc(c.partsOf(name), func(p part) bool { return p.busy != nil && p.busy() })
}

// stop ends what a function has running that can be broken off. It may wait,
// and takes locks, so the caller must not hold any.
func (c *Core) stop(name string) {
	switch name {
	case "schedules":
		c.plans.halt(errOff)
	case "diagnose":
		c.Engine.DisableCLIAnalysis()
	}
	for _, p := range c.partsOf(name) {
		if p.stop != nil {
			p.stop()
		}
	}
}

// turn makes a new list of what is off count, before it is saved: from then on
// nothing new starts. It returns those that are to be stopped, and what takes
// it back. The caller holds desk.
func (c *Core) turn(ctx context.Context, off []string) (gone []string, back func(), err error) {
	was := c.prefs.Load()
	for _, name := range Functions {
		if !isOff(was.Off, name) && isOff(off, name) {
			gone = append(gone, name)
		}
	}
	if isOff(was.Off, "schedules") && !isOff(off, "schedules") {
		// The times that passed meanwhile are not made up for: nobody expects
		// that all equipment is contacted because a box was ticked.
		if err := c.forgive(ctx); err != nil {
			return nil, nil, err
		}
	}
	now := *was
	now.Off = off
	c.prefs.Store(&now)
	back = func() { c.prefs.Store(was) }
	for _, name := range gone {
		if c.busy(name) {
			back()
			return nil, nil, inUse[name]
		}
	}
	return gone, back, nil
}

// forgive makes every schedule count from now. The caller holds desk.
func (c *Core) forgive(ctx context.Context) error {
	list, err := setting[Schedule](ctx, c, schedulesKey)
	if err != nil || len(list) == 0 {
		return nil // one that cannot be read does not run either
	}
	for i := range list {
		list[i].Since = wall().Unix()
	}
	return NewSystemService(c).put(ctx, schedulesKey, list)
}
