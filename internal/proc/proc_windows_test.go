package proc

import (
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"
)

func TestAlive(t *testing.T) {
	self := uint32(os.Getpid())
	started, ok := creationTime(self)
	if !ok {
		t.Fatal("date de création du processus courant illisible")
	}
	if !Alive(self, started) || !Alive(self, 0) {
		t.Error("le processus courant est vivant")
	}
	if Alive(self, started+1) {
		t.Error("une date de création différente désigne un autre processus (PID réutilisé)")
	}

	cmd := exec.Command("cmd", "/c", "ping -n 30 127.0.0.1 >nul")
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	pid := uint32(cmd.Process.Pid)
	born, _ := creationTime(pid)
	if !Alive(pid, born) {
		t.Error("le processus lancé doit être vivant")
	}
	cmd.Process.Kill()
	cmd.Wait()
	if Alive(pid, born) {
		t.Error("le processus tué ne doit plus être vivant")
	}
}

// KillTree tue le processus et ses descendants (ici cmd et son ping), jamais un PID
// dont la date de création ne correspond pas.
func TestKillTree(t *testing.T) {
	cmd := exec.Command("cmd", "/c", "ping -n 30 127.0.0.1 >nul")
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	defer cmd.Process.Kill()
	pid := uint32(cmd.Process.Pid)
	born, _ := creationTime(pid)
	// le ping, enfant de cmd : il lui faut un instant pour naître
	var child uint32
	for deadline := time.Now().Add(5 * time.Second); child == 0 && time.Now().Before(deadline); time.Sleep(50 * time.Millisecond) {
		parents, names, _ := table()
		for c, p := range parents {
			if p == pid && strings.EqualFold(names[c], "ping.exe") {
				child = c
			}
		}
	}
	if child == 0 {
		t.Fatal("le ping lancé par cmd est introuvable")
	}
	childBorn, _ := creationTime(child)
	if err := KillTree(pid, born+1); err == nil {
		t.Fatal("une date de création différente : rien ne doit être tué")
	}
	if !Alive(pid, born) {
		t.Fatal("tué malgré une date de création différente")
	}
	if err := KillTree(pid, born); err != nil {
		t.Fatal(err)
	}
	cmd.Wait()
	for deadline := time.Now().Add(2 * time.Second); Alive(child, childBorn) && time.Now().Before(deadline); time.Sleep(20 * time.Millisecond) {
	}
	if Alive(pid, born) || Alive(child, childBorn) {
		t.Errorf("toujours vivants : cmd %v, ping %v", Alive(pid, born), Alive(child, childBorn))
	}
}

// Sous go test, aucun parent n'est Claude Code : la recherche échoue proprement.
func TestFindClaudeAbsent(t *testing.T) {
	if _, _, ok := FindClaude(); ok {
		t.Skip("lancé sous Claude Code : la recherche aboutit, c'est normal")
	}
}
