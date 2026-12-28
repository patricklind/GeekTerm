package transfer

import (
	"errors"
	"strconv"

	"github.com/geekterm/geekterm/internal/sshconfig"
	"golang.org/x/sys/windows/registry"
)

func puttySessions() ([]*saved, error) {
	const path = `Software\SimonTatham\PuTTY\Sessions`
	k, err := registry.OpenKey(registry.CURRENT_USER, path, registry.READ)
	if errors.Is(err, registry.ErrNotExist) {
		return nil, errNoPuTTY
	} else if err != nil {
		return nil, err
	}
	defer k.Close()
	names, err := k.ReadSubKeyNames(-1)
	if err != nil {
		return nil, err
	}
	if len(names) > maxSessions {
		return nil, sshconfig.ErrTooLarge
	}
	var list []*saved
	for _, n := range names {
		s, err := puttyKeyOf(path+`\`+n, unescape(n))
		if err != nil {
			return nil, err
		}
		list = append(list, s)
	}
	return sorted(list), nil
}

func puttyKeyOf(path, name string) (*saved, error) {
	k, err := registry.OpenKey(registry.CURRENT_USER, path, registry.QUERY_VALUE)
	if err != nil {
		return nil, err
	}
	defer k.Close()
	names, err := k.ReadValueNames(-1)
	if err != nil {
		return nil, err
	}
	s := &saved{name, "", map[string]string{}}
	for _, n := range names {
		if v, _, err := k.GetStringValue(n); err == nil {
			s.set(n, v)
		} else if v, _, err := k.GetIntegerValue(n); err == nil {
			s.set(n, strconv.FormatUint(v, 10))
		}
	}
	return s, nil
}
