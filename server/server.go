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
	expiresAt time.Time
	joined    bool
}

type service struct {
	ttl    time.Duration
	mu     sync.Mutex
	games  map[string]struct{}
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
		games:  make(map[string]struct{}),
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
	tokens := make(map[string]string, len(req.Players))
	states := make(map[string]*tokenState, len(req.Players))
	expiresAt := time.Now().Add(s.ttl)
	for _, p := range req.Players {
		token, err := randomValue(32)
		if err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "could not create game"})
			return
		}
		tokens[p.ID] = token
		states[token] = &tokenState{gameID: gameID, playerID: p.ID, expiresAt: expiresAt}
	}

	s.mu.Lock()
	s.games[gameID] = struct{}{}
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

func (s *service) join(gameID, token string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	state, ok := s.tokens[token]
	if !ok || state.gameID != gameID {
		return errInvalidToken
	}
	if !state.joined && !time.Now().Before(state.expiresAt) {
		delete(s.tokens, token)
		return errTokenExpired
	}
	state.joined = true
	return nil
}

type clientMessage struct {
	Type   string `json:"type"`
	GameID string `json:"gameId"`
	Token  string `json:"token"`
}

type serverMessage struct {
	Type  string `json:"type"`
	Error string `json:"error,omitempty"`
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
	if err := s.join(msg.GameID, msg.Token); err != nil {
		reject(conn, err.Error())
		return
	}
	if err := conn.WriteJSON(serverMessage{Type: "joined"}); err != nil {
		return
	}

	// Keep the connection open until the client disconnects.
	for {
		if _, _, err := conn.ReadMessage(); err != nil {
			return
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
