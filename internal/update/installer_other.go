//go:build !windows

package update

import "errors"

// Kind is how this copy was installed, if it is by an installer that must do the
// update too.
func Kind() string { return "" }

// Hand lets a helper install the new version when this process has ended.
func Hand(Job) error { return errors.New("GeekTerm cannot update itself on this system") }

func install(int, Job, string) {}
