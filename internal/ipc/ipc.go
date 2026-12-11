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

// Path donne la socket de l'utilisateur courant : ~/.peons/peons.sock.
//
// Surtout pas dans AppData : l'application de bureau Claude existe en paquet MSIX, et
// Windows y redirige tout AppData, pour elle et ses enfants (hooks compris), vers
// Packages\…\LocalCache. Une socket Unix ne survit pas à cette redirection : connect
// échoue toujours, son fichier ne peut plus être supprimé, et le bind du lancement
// suivant échoue (« An invalid argument was supplied »). Le CLI, lui, ne verrait pas
// la même socket. Le reste du profil n'est pas redirigé.
func Path() (string, error) {
	if dir := os.Getenv("XDG_RUNTIME_DIR"); dir != "" { // Linux : tmpfs privé, vidé à la déconnexion
		return filepath.Join(dir, "peons", "peons.sock"), nil
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(home, ".peons", "peons.sock"), nil
}

// dial se connecte à l'application. Une version jusqu'à la 0.1.11 peut encore tourner
// après une mise à jour : elle écoute dans le dossier de cache, et sans ce repli
// les hooks en lanceraient une seconde à côté.
func dial() (net.Conn, error) {
	path, err := Path()
	if err != nil {
		return nil, err
	}
	conn, err := net.DialTimeout("unix", path, dialTime)
	if err == nil {
		return conn, nil
	}
	if dir, e := os.UserCacheDir(); e == nil {
		if old, e := net.DialTimeout("unix", filepath.Join(dir, "peons", "peons.sock"), dialTime); e == nil {
			return old, nil
		}
	}
	return nil, err
}

// Send livre un événement à l'application. Il rend une erreur si personne
// n'écoute : l'appelant (le hook) peut alors la démarrer.
func Send(ev session.Event) error {
	body, err := json.Marshal(ev)
	if err != nil {
		return err
	}
	conn, err := dial()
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
	body, err := json.Marshal(struct {
		Req Request `json:"req"`
	}{req})
	if err != nil {
		return r, err
	}
	conn, err := dial()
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
	conn, err := dial()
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
	// socket l'une à l'autre, et le bind échouait (« Only one usage… »), quand
	// les deux n'écoutaient pas chacune de leur côté.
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
	// reste d'un plantage : personne n'écoute dessus. S'il résiste, bind échouerait
	// avec une erreur bien moins claire.
	if err := os.Remove(path); err != nil && !errors.Is(err, os.ErrNotExist) {
		lk.Close()
		return nil, fmt.Errorf("socket périmée impossible à supprimer : %w", err)
	}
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
