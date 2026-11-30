package ipc

import (
	"fmt"
	"net"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"testing"
	"time"

	"peons/internal/session"
)

// isolate envoie la socket dans un dossier de test.
func isolate(t *testing.T) {
	t.Helper()
	dir := t.TempDir()
	t.Setenv("XDG_RUNTIME_DIR", dir)
	t.Setenv("LocalAppData", dir) // os.UserCacheDir sous Windows
}

func listen(t *testing.T) (*Server, chan session.Event) {
	t.Helper()
	got := make(chan session.Event, 64)
	s, err := Listen(func(ev session.Event) { got <- ev })
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(s.Close)
	return s, got
}

func TestSendReachesServer(t *testing.T) {
	isolate(t)
	_, got := listen(t)
	want := session.Event{Session: "s1", Name: "Stop", Cwd: `E:\Dev\peons`, PID: 42, Started: 7}
	if err := Send(want); err != nil {
		t.Fatal(err)
	}
	select {
	case ev := <-got:
		if ev != want {
			t.Errorf("reçu %+v, attendu %+v", ev, want)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("événement non reçu")
	}
}

func TestSendWithoutServerFails(t *testing.T) {
	isolate(t)
	if err := Send(session.Event{Session: "s", Name: "Stop"}); err == nil {
		t.Error("Send doit échouer quand personne n'écoute")
	}
	if Running() {
		t.Error("Running doit être faux")
	}
}

func TestSecondInstanceIsRefused(t *testing.T) {
	isolate(t)
	listen(t)
	if _, err := Listen(func(session.Event) {}); err != ErrRunning {
		t.Errorf("erreur %v, attendu ErrRunning", err)
	}
}

// Plusieurs hooks simultanés lancent chacun l'application : un seul processus
// doit écouter, les autres doivent s'effacer avec ErrRunning, jamais une erreur
// de bind (« bind: An invalid argument was supplied » sous Windows).
func TestSimultaneousStartsOneWinner(t *testing.T) {
	isolate(t)
	const n = 6
	at := strconv.FormatInt(time.Now().Add(800*time.Millisecond).UnixNano(), 10)
	outs := make([]chan string, n)
	for i := range outs {
		outs[i] = make(chan string, 1)
		cmd := exec.Command(os.Args[0], "-test.run=^TestRaceHelper$", "-test.v")
		cmd.Env = append(os.Environ(), "PEONS_RACE_AT="+at)
		go func(ch chan string) {
			out, _ := cmd.CombinedOutput()
			ch <- string(out)
		}(outs[i])
	}
	won := 0
	for _, ch := range outs {
		switch out := <-ch; {
		case strings.Contains(out, "RACE:won"):
			won++
		case strings.Contains(out, "RACE:running"):
		default:
			t.Errorf("instance en échec : %s", out)
		}
	}
	if won != 1 {
		t.Errorf("%d instances écoutent, attendu 1", won)
	}
}

// TestRaceHelper n'est pas un test : TestSimultaneousStartsOneWinner relance le
// binaire de test dessus pour avoir de vrais processus concurrents.
func TestRaceHelper(t *testing.T) {
	at, err := strconv.ParseInt(os.Getenv("PEONS_RACE_AT"), 10, 64)
	if err != nil {
		t.Skip("processus auxiliaire de TestSimultaneousStartsOneWinner")
	}
	for time.Now().UnixNano() < at { // tous partent au même instant
	}
	s, err := Listen(func(session.Event) {})
	switch {
	case err == ErrRunning:
		fmt.Println("RACE:running")
	case err != nil:
		fmt.Println("RACE:fail", err)
	default:
		fmt.Println("RACE:won")
		time.Sleep(1500 * time.Millisecond) // les autres doivent la trouver en place
		s.Close()
	}
}

func TestStaleSocketIsReplaced(t *testing.T) {
	isolate(t)
	s, _ := listen(t)
	path, _ := Path()
	// simule un plantage : la socket reste sur le disque sans personne derrière
	s.cancel()
	s.ln.(*net.UnixListener).SetUnlinkOnClose(false)
	s.ln.Close()
	<-s.done
	s.lock.Close() // le système relâche le verrou d'un processus mort
	if _, err := os.Stat(path); err != nil {
		t.Skip("cette plateforme a retiré le fichier :", err)
	}
	if _, got := listen(t); got == nil {
		t.Fatal("la socket périmée doit être reprise")
	}
}

func TestGarbageIsDropped(t *testing.T) {
	isolate(t)
	_, got := listen(t)
	path, _ := Path()
	for _, junk := range []string{
		"", "pas du json", `{"event":"Stop"}`, `{"session":"s"}`,
		`{"session":"` + strings.Repeat("x", 129) + `","event":"Stop"}`,
		`{"session":"s","event":"Stop","cwd":"` + strings.Repeat("x", maxMessage) + `"}`,
	} {
		c, err := net.Dial("unix", path)
		if err != nil {
			t.Fatal(err)
		}
		c.Write([]byte(junk))
		c.Close()
	}
	if err := Send(session.Event{Session: "ok", Name: "Stop"}); err != nil {
		t.Fatal(err)
	}
	select {
	case ev := <-got:
		if ev.Session != "ok" {
			t.Errorf("un message invalide est passé : %+v", ev)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("le message valide n'est pas arrivé")
	}
	select {
	case ev := <-got:
		t.Errorf("message en trop : %+v", ev)
	case <-time.After(100 * time.Millisecond):
	}
}

func TestSlowClientDoesNotBlockOthers(t *testing.T) {
	isolate(t)
	_, got := listen(t)
	path, _ := Path()
	// un client qui se connecte et ne dit rien occupe une place, pas le serveur
	idle, err := net.Dial("unix", path)
	if err != nil {
		t.Fatal(err)
	}
	defer idle.Close()
	if err := Send(session.Event{Session: "fast", Name: "Stop"}); err != nil {
		t.Fatal(err)
	}
	select {
	case <-got:
	case <-time.After(time.Second):
		t.Fatal("un client lent bloque les autres")
	}
}
