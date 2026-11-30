//go:build unix

package ipc

import (
	"os"

	"golang.org/x/sys/unix"
)

// lock prend sans attendre le verrou exclusif de l'instance. Il rend ErrRunning
// si un autre processus le tient. Le noyau le relâche à la mort du processus.
func lock(path string) (*os.File, error) {
	f, err := os.OpenFile(path, os.O_RDWR|os.O_CREATE, 0o600)
	if err != nil {
		return nil, err
	}
	if err := unix.Flock(int(f.Fd()), unix.LOCK_EX|unix.LOCK_NB); err != nil {
		f.Close()
		if err == unix.EWOULDBLOCK {
			return nil, ErrRunning
		}
		return nil, err
	}
	return f, nil
}
