package integration_test

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gorilla/websocket"

	gameserver "github.com/M7011E-org/game-service/server"
	matchgame "matchmaking/src/game"
	"matchmaking/src/matchmaking"
)

type joinGameMessage struct {
	Type   string `json:"type"`
	GameID string `json:"gameId"`
	Token  string `json:"token"`
}

type gameStatus struct {
	Turn     string `json:"turn"`
	LastMove string `json:"lastMove"`
	FEN      string `json:"fen"`
	Outcome  string `json:"outcome"`
	Method   string `json:"method"`
}

type serverMessage struct {
	Type   string      `json:"type"`
	Error  string      `json:"error"`
	Color  string      `json:"color"`
	Status *gameStatus `json:"status"`
}

func TestMatchmakingClientCreatesGameAndPlayersJoin(t *testing.T) {
	srv := httptest.NewServer(gameserver.NewHandler(time.Minute))
	defer srv.Close()
	client := matchgame.NewClient(srv.URL)

	g, err := client.Create(context.Background(), matchmaking.Match{
		A: matchmaking.Player{ID: "y", Rating: 1500, Mode: "blitz"},
		B: matchmaking.Player{ID: "z", Rating: 1540, Mode: "blitz"},
	})
	if err != nil {
		t.Fatalf("create game: %v", err)
	}
	if g.ID == "" || g.Tokens["y"] == "" || g.Tokens["z"] == "" || g.Tokens["y"] == g.Tokens["z"] {
		t.Fatalf("unexpected game response: %+v", g)
	}

	first := dialWS(t, srv.URL)
	defer first.Close()
	writeJoin(t, first, g.ID, g.Tokens["y"])
	expectType(t, first, "waiting")

	second := dialWS(t, srv.URL)
	defer second.Close()
	writeJoin(t, second, g.ID, g.Tokens["z"])
	firstMsg := expectType(t, first, "started")
	secondMsg := expectType(t, second, "started")

	if firstMsg.Color == "" || secondMsg.Color == "" || firstMsg.Color == secondMsg.Color {
		t.Fatalf("colors = %q, %q; want distinct non-empty colors", firstMsg.Color, secondMsg.Color)
	}
	if _, ok := map[string]bool{"white": true, "black": true}[firstMsg.Color]; !ok {
		t.Fatalf("first color = %q, want white or black", firstMsg.Color)
	}
	if firstMsg.Status == nil || secondMsg.Status == nil {
		t.Fatalf("started messages missing status: first=%+v second=%+v", firstMsg, secondMsg)
	}
	if firstMsg.Status.Turn != "white" || firstMsg.Status.FEN == "" || firstMsg.Status.Outcome != "*" {
		t.Fatalf("initial status = %+v", firstMsg.Status)
	}

	// A player who has joined can reconnect with the same token.
	reconnect := dialWS(t, srv.URL)
	defer reconnect.Close()
	writeJoin(t, reconnect, g.ID, g.Tokens["y"])
	reconnectMsg := expectType(t, reconnect, "started")
	if reconnectMsg.Color != firstMsg.Color {
		t.Fatalf("reconnect color = %q, want %q", reconnectMsg.Color, firstMsg.Color)
	}

	// A wrong token gets an error and the connection is closed.
	wrong := dialWS(t, srv.URL)
	defer wrong.Close()
	writeJoin(t, wrong, g.ID, "wrong-token")
	msg := readMessage(t, wrong)
	if msg.Type != "error" || msg.Error == "" {
		t.Fatalf("wrong token response = %+v, want error", msg)
	}
	if _, _, err := wrong.ReadMessage(); err == nil {
		t.Fatal("connection stayed open after wrong token")
	}
}

func TestInvalidCreateGameRequests(t *testing.T) {
	srv := httptest.NewServer(gameserver.NewHandler(time.Minute))
	defer srv.Close()

	tests := []struct {
		name string
		body string
	}{
		{"malformed JSON", `{"mode":`},
		{"missing mode", `{"players":[{"id":"y","rating":1500},{"id":"z","rating":1540}]}`},
		{"one player", `{"mode":"blitz","players":[{"id":"y","rating":1500}]}`},
		{"three players", `{"mode":"blitz","players":[{"id":"y","rating":1500},{"id":"z","rating":1540},{"id":"x","rating":1500}]}`},
		{"same player IDs", `{"mode":"blitz","players":[{"id":"y","rating":1500},{"id":"y","rating":1540}]}`},
		{"missing player ID", `{"mode":"blitz","players":[{"id":"","rating":1500},{"id":"z","rating":1540}]}`},
		{"rating too low", `{"mode":"blitz","players":[{"id":"y","rating":0},{"id":"z","rating":1540}]}`},
		{"rating too high", `{"mode":"blitz","players":[{"id":"y","rating":1500},{"id":"z","rating":10000}]}`},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			resp, err := http.Post(srv.URL+"/games", "application/json", strings.NewReader(tc.body))
			if err != nil {
				t.Fatal(err)
			}
			defer resp.Body.Close()
			if resp.StatusCode != http.StatusBadRequest {
				b, _ := io.ReadAll(resp.Body)
				t.Fatalf("status = %d, want 400 (body: %s)", resp.StatusCode, b)
			}
		})
	}
}

func TestExpiredUnusedTokenIsRejected(t *testing.T) {
	const ttl = 30 * time.Millisecond
	srv := httptest.NewServer(gameserver.NewHandler(ttl))
	defer srv.Close()
	client := matchgame.NewClient(srv.URL)

	g, err := client.Create(context.Background(), matchmaking.Match{
		A: matchmaking.Player{ID: "y", Rating: 1500, Mode: "blitz"},
		B: matchmaking.Player{ID: "z", Rating: 1540, Mode: "blitz"},
	})
	if err != nil {
		t.Fatalf("create game: %v", err)
	}
	time.Sleep(3 * ttl)

	conn := dialWS(t, srv.URL)
	defer conn.Close()
	writeJoin(t, conn, g.ID, g.Tokens["y"])
	msg := readMessage(t, conn)
	if msg.Type != "error" || msg.Error == "" {
		t.Fatalf("expired token response = %+v, want error", msg)
	}
	if _, _, err := conn.ReadMessage(); err == nil {
		t.Fatal("connection stayed open after expired token")
	}
}

func TestJoinedTokenCanReconnectAfterExpiry(t *testing.T) {
	const ttl = 30 * time.Millisecond
	srv := httptest.NewServer(gameserver.NewHandler(ttl))
	defer srv.Close()
	client := matchgame.NewClient(srv.URL)

	g, err := client.Create(context.Background(), matchmaking.Match{
		A: matchmaking.Player{ID: "y", Rating: 1500, Mode: "blitz"},
		B: matchmaking.Player{ID: "z", Rating: 1540, Mode: "blitz"},
	})
	if err != nil {
		t.Fatalf("create game: %v", err)
	}
	first := dialWS(t, srv.URL)
	writeJoin(t, first, g.ID, g.Tokens["y"])
	expectType(t, first, "waiting")
	secondPlayer := dialWS(t, srv.URL)
	writeJoin(t, secondPlayer, g.ID, g.Tokens["z"])
	firstStarted := expectType(t, first, "started")
	expectType(t, secondPlayer, "started")
	first.Close()
	secondPlayer.Close()

	time.Sleep(3 * ttl)

	reconnect := dialWS(t, srv.URL)
	defer reconnect.Close()
	writeJoin(t, reconnect, g.ID, g.Tokens["y"])
	reconnectMsg := expectType(t, reconnect, "started")
	if reconnectMsg.Color != firstStarted.Color {
		t.Fatalf("reconnect color = %q, want %q", reconnectMsg.Color, firstStarted.Color)
	}
}

func dialWS(t *testing.T, httpURL string) *websocket.Conn {
	t.Helper()
	wsURL := "ws" + strings.TrimPrefix(httpURL, "http") + "/ws"
	conn, resp, err := websocket.DefaultDialer.Dial(wsURL, nil)
	if err != nil {
		t.Fatalf("dial %s: %v", wsURL, err)
	}
	if resp != nil && resp.Body != nil {
		resp.Body.Close()
	}
	_ = conn.SetReadDeadline(time.Now().Add(3 * time.Second))
	return conn
}

func writeJoin(t *testing.T, conn *websocket.Conn, gameID, token string) {
	t.Helper()
	if err := conn.WriteJSON(joinGameMessage{Type: "join_game", GameID: gameID, Token: token}); err != nil {
		t.Fatalf("write join_game: %v", err)
	}
}

func readMessage(t *testing.T, conn *websocket.Conn) serverMessage {
	t.Helper()
	_, data, err := conn.ReadMessage()
	if err != nil {
		t.Fatalf("read message: %v", err)
	}
	var msg serverMessage
	if err := json.Unmarshal(data, &msg); err != nil {
		t.Fatalf("decode message %q: %v", data, err)
	}
	return msg
}

func expectType(t *testing.T, conn *websocket.Conn, want string) serverMessage {
	t.Helper()
	msg := readMessage(t, conn)
	if msg.Type != want {
		t.Fatalf("message = %+v, want type %q", msg, want)
	}
	return msg
}
