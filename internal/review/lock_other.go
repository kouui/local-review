//go:build !unix

package review

import (
	"os"
	"sync"
)

var lockMu sync.Mutex

// lockFile serializes state access within this process where flock is unavailable.
func lockFile(path string, exclusive bool) (func(), error) {
	f, err := os.OpenFile(path, os.O_RDWR|os.O_CREATE|os.O_APPEND, 0o666)
	if err != nil {
		return nil, err
	}
	f.Close()
	lockMu.Lock()
	return lockMu.Unlock, nil
}
