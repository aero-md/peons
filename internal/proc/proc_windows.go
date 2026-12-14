package proc

import (
	"fmt"
	"os"
	"strings"
	"syscall"
	"unsafe"
)

const (
	processQueryLimitedInformation = 0x1000
	stillActive                    = 259
	errorAccessDenied              = syscall.Errno(5)
)

// FindClaude remonte les parents du processus courant jusqu'à Claude Code et
// donne son PID et sa date de création (FILETIME UTC, tel que GetProcessTimes
// la rend).
func FindClaude() (pid uint32, started int64, ok bool) {
	parents, names, err := table()
	if err != nil {
		return 0, 0, false
	}
	var nodeFallback uint32
	pid = uint32(os.Getpid())
	for i := 0; i < 8; i++ {
		parent, ok := parents[pid]
		if !ok || parent == 0 {
			break
		}
		pid = parent
		switch strings.ToLower(names[pid]) {
		case "claude.exe":
			t, ok := creationTime(pid)
			return pid, t, ok
		case "node.exe":
			// une installation npm lance Claude Code sous node : on garde le plus proche
			if nodeFallback == 0 {
				nodeFallback = pid
			}
		}
	}
	if nodeFallback != 0 {
		if t, ok := creationTime(nodeFallback); ok {
			return nodeFallback, t, true
		}
	}
	return 0, 0, false
}

// Alive dit si le processus existe encore. started (date de création) évite de
// confondre avec un autre processus qui aurait repris le PID ; 0 l'ignore.
func Alive(pid uint32, started int64) bool {
	h, err := syscall.OpenProcess(processQueryLimitedInformation, false, pid)
	if err != nil {
		// accès refusé : il existe mais appartient à quelqu'un d'autre
		return err == errorAccessDenied
	}
	defer syscall.CloseHandle(h)
	var code uint32
	if syscall.GetExitCodeProcess(h, &code) == nil && code != stillActive {
		return false
	}
	if started == 0 {
		return true
	}
	t, ok := creationOf(h)
	return !ok || t == started
}

// KillTree termine le processus pid et tous ses descendants (shells, serveurs MCP,
// processus lancés en arrière-plan…), comme une fin de session qui ne laisse rien
// traîner. started (date de création) doit être celle de pid : un PID repris par un autre
// processus n'est jamais tué ; 0 l'ignore. Les descendants sont relevés avant de tuer :
// un enfant né avant son « parent » est un PID réutilisé, pas un descendant.
func KillTree(pid uint32, started int64) error {
	root, ok := creationTime(pid)
	if !ok || started != 0 && root != started {
		return fmt.Errorf("processus %d introuvable (déjà terminé ?)", pid)
	}
	parents, _, err := table()
	if err != nil {
		return err
	}
	children := map[uint32][]uint32{}
	for c, p := range parents {
		if c != p && c != 0 {
			children[p] = append(children[p], c)
		}
	}
	var tree []uint32
	seen := map[uint32]bool{pid: true}
	var walk func(p uint32, born int64)
	walk = func(p uint32, born int64) {
		for _, c := range children[p] {
			t, ok := creationTime(c)
			if seen[c] || !ok || t < born {
				continue
			}
			seen[c] = true
			tree = append(tree, c)
			walk(c, t)
		}
	}
	walk(pid, root)
	if err := terminate(pid, root); err != nil {
		return err
	}
	for _, c := range tree { // Claude d'abord : il ne réagit pas à la mort de ses enfants
		terminate(c, 0)
	}
	return nil
}

const processTerminate = 0x0001

// terminate tue un processus (started : sa date de création, vérifiée ; 0 l'ignore).
func terminate(pid uint32, started int64) error {
	h, err := syscall.OpenProcess(processTerminate|processQueryLimitedInformation, false, pid)
	if err != nil {
		return fmt.Errorf("processus %d : %w", pid, err)
	}
	defer syscall.CloseHandle(h)
	if started != 0 {
		if t, ok := creationOf(h); !ok || t != started {
			return fmt.Errorf("processus %d remplacé", pid)
		}
	}
	return syscall.TerminateProcess(h, 1)
}

func table() (parents map[uint32]uint32, names map[uint32]string, err error) {
	snap, err := syscall.CreateToolhelp32Snapshot(syscall.TH32CS_SNAPPROCESS, 0)
	if err != nil {
		return nil, nil, err
	}
	defer syscall.CloseHandle(snap)
	parents, names = map[uint32]uint32{}, map[uint32]string{}
	var e syscall.ProcessEntry32
	e.Size = uint32(unsafe.Sizeof(e))
	for err = syscall.Process32First(snap, &e); err == nil; err = syscall.Process32Next(snap, &e) {
		parents[e.ProcessID] = e.ParentProcessID
		names[e.ProcessID] = syscall.UTF16ToString(e.ExeFile[:])
	}
	return parents, names, nil
}

func creationTime(pid uint32) (int64, bool) {
	h, err := syscall.OpenProcess(processQueryLimitedInformation, false, pid)
	if err != nil {
		return 0, false
	}
	defer syscall.CloseHandle(h)
	return creationOf(h)
}

func creationOf(h syscall.Handle) (int64, bool) {
	var creation, exit, kernel, user syscall.Filetime
	if syscall.GetProcessTimes(h, &creation, &exit, &kernel, &user) != nil {
		return 0, false
	}
	return int64(creation.HighDateTime)<<32 | int64(creation.LowDateTime), true
}
