// Package ipc relie les hooks (un processus par événement) à l'application par
// une socket Unix, présente sur Windows 10+, Linux et macOS : pas de port TCP
// ouvert à tout le monde, et la socket est dans un dossier propre à l'utilisateur.
//
// L'application ne fait confiance à rien de ce qui arrive : taille, durée et
// nombre de connexions simultanées sont bornés, les champs sont validés.
package ipc

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"path/filepath"
	"time"

	"peons/internal/session"
)

const (
	maxMessage = 16 << 10 // un événement fait quelques centaines d'octets
	maxConns   = 16       // connexions traitées en même temps
	connTime   = 2 * time.Second
	dialTime   = 300 * time.Millisecond
)

// ErrRunning : une autre instance écoute déjà.
var ErrRunning = errors.New("peons tourne déjà")

// Path donne la socket de l'utilisateur courant.
func Path() (string, error) {
	dir := os.Getenv("XDG_RUNTIME_DIR") // Linux : tmpfs privé, vidé à la déconnexion
	if dir == "" {
		var err error
		if dir, err = os.UserCacheDir(); err != nil {
			return "", err
		}
	}
	return filepath.Join(dir, "peons", "peons.sock"), nil
}

// Send livre un événement à l'application. Il rend une erreur si personne
// n'écoute : l'appelant (le hook) peut alors la démarrer.
func Send(ev session.Event) error {
	path, err := Path()
	if err != nil {
		return err
	}
	body, err := json.Marshal(ev)
	if err != nil {
		return err
	}
	conn, err := net.DialTimeout("unix", path, dialTime)
	if err != nil {
		return err
	}
	defer conn.Close()
	conn.SetWriteDeadline(time.Now().Add(time.Second))
	_, err = conn.Write(body)
	return err
}

// OpenSettings est l'événement de contrôle qui demande à l'application déjà
// lancée d'ouvrir ses réglages (un second lancement de l'exécutable l'envoie).
const OpenSettings = "peons.settings"

// SendOpenSettings demande à l'application qui tourne d'ouvrir ses réglages.
func SendOpenSettings() error {
	return Send(session.Event{Session: "control", Name: OpenSettings})
}

// Request est une question posée à l'application, qui répond sur la même connexion :
// c'est ainsi que le serveur MCP d'un chef d'équipe (peons mcp) lui parle. Sur le fil,
// {"req": {...}} ; un événement de hook, lui, est l'objet nu.
type Request struct {
	Op      string            `json:"op"`
	PID     uint32            `json:"pid,omitempty"`     // processus Claude Code de l'appelant : sa session
	Started int64             `json:"started,omitempty"` // date de création du processus, contre la réutilisation du PID
	Args    map[string]string `json:"args,omitempty"`
}

// Reply : la réponse à une Request ; Err non vide si l'application refuse.
type Reply struct {
	Err  string          `json:"err,omitempty"`
	Data json.RawMessage `json:"data,omitempty"`
}

const maxReply = 256 << 10 // l'état d'une équipe tient en quelques Ko

// Ask pose une question à l'application et attend sa réponse (au plus connTime).
func Ask(req Request) (Reply, error) {
	var r Reply
	path, err := Path()
	if err != nil {
		return r, err
	}
	body, err := json.Marshal(struct {
		Req Request `json:"req"`
	}{req})
	if err != nil {
		return r, err
	}
	conn, err := net.DialTimeout("unix", path, dialTime)
	if err != nil {
		return r, err
	}
	defer conn.Close()
	conn.SetDeadline(time.Now().Add(connTime))
	if _, err := conn.Write(body); err != nil {
		return r, err
	}
	if err := json.NewDecoder(io.LimitReader(conn, maxReply)).Decode(&r); err != nil {
		return r, fmt.Errorf("pas de réponse de peons : %w", err)
	}
	return r, nil
}

// Running dit si une application écoute.
func Running() bool {
	path, err := Path()
	if err != nil {
		return false
	}
	conn, err := net.DialTimeout("unix", path, dialTime)
	if err != nil {
		return false
	}
	conn.Close()
	return true
}

// Server reçoit les événements.
type Server struct {
	ln     net.Listener
	lock   *os.File // verrou d'instance, tenu jusqu'à Close
	cancel context.CancelFunc
	done   chan struct{}
}

// Listen ouvre la socket et appelle handle pour chaque événement valide, depuis
// une goroutine du serveur (handle doit donc être sûr en concurrence). Il
// rend ErrRunning si une autre instance écoute déjà ; une socket laissée par un
// plantage est reprise.
func Listen(handle func(session.Event)) (*Server, error) { return ListenWith(handle, nil) }

// ListenWith : Listen, et answer répond aux requêtes (Request), elle aussi depuis une
// goroutine du serveur, en moins de connTime. nil : les requêtes sont ignorées.
func ListenWith(handle func(session.Event), answer func(Request) Reply) (*Server, error) {
	path, err := Path()
	if err != nil {
		return nil, err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return nil, err
	}
	// Plusieurs hooks simultanés lancent chacun l'application. Sans verrou, deux
	// instances passaient le test « quelqu'un écoute ? », se supprimaient la
	// socket l'une à l'autre, et le bind échouait (« Only one usage… », ou
	// « An invalid argument was supplied » sur un fichier en cours de
	// suppression), quand les deux n'écoutaient pas chacune de leur côté.
	// Seul le détenteur du verrou touche à la socket. Le fichier .lock reste sur
	// le disque : le supprimer rouvrirait la course.
	lk, err := lock(path + ".lock")
	if err != nil {
		return nil, err
	}
	if Running() { // une version d'avant le verrou peut encore tourner
		lk.Close()
		return nil, ErrRunning
	}
	os.Remove(path) // reste d'un plantage : personne n'écoute dessus
	ln, err := net.Listen("unix", path)
	if err != nil {
		lk.Close()
		return nil, err
	}
	ctx, cancel := context.WithCancel(context.Background())
	s := &Server{ln: ln, lock: lk, cancel: cancel, done: make(chan struct{})}
	go s.serve(ctx, handle, answer)
	return s, nil
}

// Close arrête d'écouter, attend la fin du service et supprime la socket.
func (s *Server) Close() {
	s.cancel()
	s.ln.Close() // net supprime le fichier d'une socket qu'il a créée
	<-s.done
	s.lock.Close() // après la suppression de la socket, sinon on effacerait celle du suivant
}

func (s *Server) serve(ctx context.Context, handle func(session.Event), answer func(Request) Reply) {
	defer close(s.done)
	slots := make(chan struct{}, maxConns)
	for {
		conn, err := s.ln.Accept()
		if err != nil {
			if ctx.Err() != nil {
				break
			}
			time.Sleep(50 * time.Millisecond) // erreur transitoire : pas de boucle serrée
			continue
		}
		select {
		case slots <- struct{}{}:
			go func() {
				defer func() { <-slots }()
				serveConn(conn, handle, answer)
			}()
		default:
			conn.Close() // saturé : on abandonne cet événement plutôt que d'accumuler
		}
	}
	for i := 0; i < maxConns; i++ { // laisse finir les connexions en cours
		slots <- struct{}{}
	}
}

// serveConn lit un message : un événement (le hook écrit puis ferme), ou une requête,
// à laquelle on répond sur la même connexion. Le premier objet JSON suffit : on
// n'attend pas la fin de la connexion, que celui qui pose une question garde ouverte.
func serveConn(conn net.Conn, handle func(session.Event), answer func(Request) Reply) {
	defer conn.Close()
	conn.SetDeadline(time.Now().Add(connTime))
	var m struct {
		session.Event
		Req *Request `json:"req"`
	}
	if json.NewDecoder(io.LimitReader(conn, maxMessage+1)).Decode(&m) != nil {
		return
	}
	if m.Req != nil {
		if answer != nil && validRequest(*m.Req) {
			json.NewEncoder(conn).Encode(answer(*m.Req))
		}
		return
	}
	if !valid(m.Event) {
		return
	}
	handle(m.Event)
}

func validRequest(r Request) bool {
	if r.Op == "" || len(r.Op) > 64 || len(r.Args) > 16 {
		return false
	}
	for k, v := range r.Args {
		if len(k) > 64 || len(v) > 8192 {
			return false
		}
	}
	return true
}

func valid(ev session.Event) bool {
	return ev.Session != "" && len(ev.Session) <= 128 && ev.Name != "" && len(ev.Name) <= 64 &&
		len(ev.Cwd) <= 4096 && len(ev.Tool) <= 128 && len(ev.Transcript) <= 4096 &&
		len(ev.Agent) <= 128 && len(ev.AgentType) <= 128 && len(ev.Team) <= 64
}
