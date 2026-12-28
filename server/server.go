// Package server implements the game service's HTTP and WebSocket API.
package server

import (
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"log"
	"net/http"
	"sync"
	"time"

	"github.com/M7011E-org/game-service/game"
	"github.com/gorilla/websocket"
)

const (
	defaultTokenTTL = 60 * time.Second
	minRating       = 1
	maxRating       = 9999
)

var (
	errInvalidGame  = errors.New("invalid game request")
	errInvalidToken = errors.New("invalid token")
	errTokenExpired = errors.New("token expired")
)

type Player struct {
	ID     string `json:"id"`
	Rating int    `json:"rating"`
}

type createGameRequest struct {
	Mode    string   `json:"mode"`
	Players []Player `json:"players"`
}

type createGameResponse struct {
	GameID string            `json:"gameId"`
	Tokens map[string]string `json:"tokens"`
}

type tokenState struct {
	gameID    string
	playerID  string
	player    *game.Player
	expiresAt time.Time
	joined    bool
}

type gameSession struct {
	game    *game.Kubechess
	players [2]*game.Player
	conns   map[*clientConn]struct{}
	started bool
}

type service struct {
	ttl    time.Duration
	mu     sync.Mutex
	games  map[string]*gameSession
	tokens map[string]*tokenState
}

// NewHandler returns an http.Handler serving POST /games, GET /ws and GET /healthz.
// Unused tokens expire after tokenTTL; a non-positive value uses the 60 second default.
func NewHandler(tokenTTL time.Duration) http.Handler {
	if tokenTTL <= 0 {
		tokenTTL = defaultTokenTTL
	}
	s := &service{
		ttl:    tokenTTL,
		games:  make(map[string]*gameSession),
		tokens: make(map[string]*tokenState),
	}
	mux := http.NewServeMux()
	mux.HandleFunc("POST /games", s.handleCreateGame)
	mux.HandleFunc("GET /ws", s.handleWS)
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
	})
	return mux
}

func (s *service) handleCreateGame(w http.ResponseWriter, r *http.Request) {
	var req createGameRequest
	dec := json.NewDecoder(r.Body)
	if err := dec.Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid JSON"})
		return
	}
	if err := dec.Decode(&struct{}{}); !errors.Is(err, io.EOF) {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid JSON"})
		return
	}
	if err := validateCreateGame(req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}

	gameID, err := randomValue(16)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "could not create game"})
		return
	}
	players := make([]*game.Player, len(req.Players))
	for i, p := range req.Players {
		players[i] = game.NewPlayer(p.ID)
	}
	match, err := game.NewKubeChess(players)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}

	tokens := make(map[string]string, len(req.Players))
	states := make(map[string]*tokenState, len(req.Players))
	expiresAt := time.Now().Add(s.ttl)
	for i, p := range req.Players {
		token, err := randomValue(32)
		if err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "could not create game"})
			return
		}
		tokens[p.ID] = token
		states[token] = &tokenState{
			gameID:    gameID,
			playerID:  p.ID,
			player:    players[i],
			expiresAt: expiresAt,
		}
	}

	s.mu.Lock()
	s.games[gameID] = &gameSession{
		game:    match,
		players: [2]*game.Player{players[0], players[1]},
		conns:   make(map[*clientConn]struct{}),
	}
	for token, state := range states {
		s.tokens[token] = state
	}
	s.mu.Unlock()

	writeJSON(w, http.StatusCreated, createGameResponse{GameID: gameID, Tokens: tokens})
}

func validateCreateGame(req createGameRequest) error {
	if req.Mode == "" {
		return errors.New("mode is required")
	}
	if len(req.Players) != 2 {
		return errors.New("exactly two players are required")
	}
	if req.Players[0].ID == "" || req.Players[1].ID == "" {
		return errors.New("player IDs are required")
	}
	if req.Players[0].ID == req.Players[1].ID {
		return errors.New("player IDs must be different")
	}
	for _, p := range req.Players {
		if p.Rating < minRating || p.Rating > maxRating {
			return errors.New("ratings must be between 1 and 9999")
		}
	}
	return nil
}

func (s *service) join(gameID, token string) (*gameSession, *game.Player, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	state, ok := s.tokens[token]
	if !ok || state.gameID != gameID {
		return nil, nil, errInvalidToken
	}
	if !state.joined && !time.Now().Before(state.expiresAt) {
		delete(s.tokens, token)
		return nil, nil, errTokenExpired
	}
	session, ok := s.games[gameID]
	if !ok {
		return nil, nil, errInvalidGame
	}
	state.joined = true
	return session, state.player, nil
}

type clientMessage struct {
	Type   string `json:"type"`
	GameID string `json:"gameId"`
	Token  string `json:"token"`
	Move   string `json:"move,omitempty"`
}

type serverMessage struct {
	Type   string           `json:"type"`
	Error  string           `json:"error,omitempty"`
	Color  game.Color       `json:"color,omitempty"`
	Status *game.GameStatus `json:"status,omitempty"`
}

type clientConn struct {
	conn    *websocket.Conn
	player  *game.Player
	writeMu sync.Mutex
}

func (c *clientConn) writeJSON(v any) error {
	c.writeMu.Lock()
	defer c.writeMu.Unlock()
	return c.writeJSONLocked(v)
}

func (c *clientConn) writeJSONLocked(v any) error {
	return c.conn.WriteJSON(v)
}

func (s *service) registerConnection(session *gameSession, cc *clientConn) error {
	cc.writeMu.Lock()
	s.mu.Lock()
	session.conns[cc] = struct{}{}

	if session.started {
		s.mu.Unlock()
		err := cc.writeJSONLocked(startedMessage(session, cc))
		cc.writeMu.Unlock()
		return err
	}

	bothConnected := true
	for _, p := range session.players {
		if !session.hasConnectionLocked(p) {
			bothConnected = false
			break
		}
	}
	if !bothConnected {
		s.mu.Unlock()
		err := cc.writeJSONLocked(serverMessage{Type: "waiting"})
		cc.writeMu.Unlock()
		return err
	}

	if err := session.game.Start(); err != nil {
		delete(session.conns, cc)
		s.mu.Unlock()
		cc.writeMu.Unlock()
		return err
	}
	session.started = true
	conns := make([]*clientConn, 0, len(session.conns))
	for c := range session.conns {
		conns = append(conns, c)
	}
	s.mu.Unlock()
	cc.writeMu.Unlock()

	s.sendStarted(session, conns)
	return nil
}

func (s *service) removeConnection(session *gameSession, cc *clientConn) {
	s.mu.Lock()
	delete(session.conns, cc)
	s.mu.Unlock()
}

func (g *gameSession) hasConnectionLocked(player *game.Player) bool {
	for cc := range g.conns {
		if cc.player == player {
			return true
		}
	}
	return false
}

func startedMessage(session *gameSession, cc *clientConn) serverMessage {
	color, _ := session.game.ColorOf(cc.player)
	status := session.game.Status()
	return serverMessage{
		Type:   "started",
		Color:  color,
		Status: &status,
	}
}

func (s *service) sendStarted(session *gameSession, conns []*clientConn) {
	for _, cc := range conns {
		if err := cc.writeJSON(startedMessage(session, cc)); err != nil {
			log.Printf("write websocket error: %v", err)
			_ = cc.conn.Close()
		}
	}
}

func (s *service) broadcastStatus(session *gameSession, status game.GameStatus) {
	s.mu.Lock()
	conns := make([]*clientConn, 0, len(session.conns))
	for cc := range session.conns {
		conns = append(conns, cc)
	}
	s.mu.Unlock()

	msg := serverMessage{Type: "status", Status: &status}
	for _, cc := range conns {
		if err := cc.writeJSON(msg); err != nil {
			log.Printf("write websocket error: %v", err)
			_ = cc.conn.Close()
		}
	}
}

var upgrader = websocket.Upgrader{
	ReadBufferSize:  1024,
	WriteBufferSize: 1024,
}

func (s *service) handleWS(w http.ResponseWriter, r *http.Request) {
	conn, err := upgrader.Upgrade(w, r, nil)
	if err != nil {
		return
	}
	defer conn.Close()
	conn.SetReadLimit(4096)

	var msg clientMessage
	if err := conn.ReadJSON(&msg); err != nil {
		reject(conn, "invalid message")
		return
	}
	if msg.Type != "join_game" {
		reject(conn, "first message must be join_game")
		return
	}
	session, player, err := s.join(msg.GameID, msg.Token)
	if err != nil {
		reject(conn, err.Error())
		return
	}

	cc := &clientConn{conn: conn, player: player}
	if err := s.registerConnection(session, cc); err != nil {
		log.Printf("register websocket: %v", err)
		s.removeConnection(session, cc)
		return
	}
	defer s.removeConnection(session, cc)

	for {
		var msg clientMessage
		if err := conn.ReadJSON(&msg); err != nil {
			return
		}

		switch msg.Type {
		case "move":
			status, err := session.game.Move(player, msg.Move)
			if err != nil {
				if err := cc.writeJSON(serverMessage{Type: "error", Error: err.Error()}); err != nil {
					return
				}
				continue
			}
			s.broadcastStatus(session, status)
		default:
			if err := cc.writeJSON(serverMessage{Type: "error", Error: "unknown message type"}); err != nil {
				return
			}
		}
	}
}

func reject(conn *websocket.Conn, reason string) {
	if err := conn.WriteJSON(serverMessage{Type: "error", Error: reason}); err != nil {
		log.Printf("write websocket error: %v", err)
	}
	_ = conn.WriteControl(
		websocket.CloseMessage,
		websocket.FormatCloseMessage(websocket.ClosePolicyViolation, reason),
		time.Now().Add(time.Second),
	)
}

func randomValue(n int) (string, error) {
	b := make([]byte, n)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(b), nil
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}
