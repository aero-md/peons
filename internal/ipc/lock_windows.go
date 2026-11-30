package ipc

import (
	"os"

	"golang.org/x/sys/windows"
)

// lock prend sans attendre le verrou exclusif de l'instance. Il rend ErrRunning
// si un autre processus le tient. Windows le relâche à la mort du processus :
// contrairement à la socket, un verrou ne survit jamais à un plantage.
func lock(path string) (*os.File, error) {
	f, err := os.OpenFile(path, os.O_RDWR|os.O_CREATE, 0o600)
	if err != nil {
		return nil, err
	}
	err = windows.LockFileEx(windows.Handle(f.Fd()),
		windows.LOCKFILE_EXCLUSIVE_LOCK|windows.LOCKFILE_FAIL_IMMEDIATELY, 0, 1, 0, new(windows.Overlapped))
	if err != nil {
		f.Close()
		if err == windows.ERROR_LOCK_VIOLATION {
			return nil, ErrRunning
		}
		return nil, err
	}
	return f, nil
}
