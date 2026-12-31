//go:build !windows

package keys

import "os"

func createPrivate(path string, how int, mode os.FileMode) (*os.File, error) {
	return os.OpenFile(path, how, mode)
}
