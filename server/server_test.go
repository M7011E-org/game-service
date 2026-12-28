package server

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gorilla/websocket"
)

func createTestGame(t *testing.T, baseURL string) createGameResponse {
	t.Helper()
	body := `{"mode":"blitz","players":[{"id":"y","rating":1500},{"id":"z","rating":1540}]}`
	resp, err := http.Post(baseURL+"/games", "application/json", bytes.NewBufferString(body))
	if err != nil {
		t.Fatalf("create game: %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("create game status = %d, want 201", resp.StatusCode)
	}
	var game createGameResponse
	if err := json.NewDecoder(resp.Body).Decode(&game); err != nil {
		t.Fatalf("decode create response: %v", err)
	}
	return game
}

func dialTestWS(t *testing.T, baseURL string) *websocket.Conn {
	t.Helper()
	wsURL := "ws" + strings.TrimPrefix(baseURL, "http") + "/ws"
	conn, _, err := websocket.DefaultDialer.Dial(wsURL, nil)
	if err != nil {
		t.Fatalf("dial %s: %v", wsURL, err)
	}
	_ = conn.SetReadDeadline(time.Now().Add(2 * time.Second))
	return conn
}

func writeTestJoin(t *testing.T, conn *websocket.Conn, gameID, token string) {
	t.Helper()
	if err := conn.WriteJSON(clientMessage{Type: "join_game", GameID: gameID, Token: token}); err != nil {
		t.Fatalf("write join: %v", err)
	}
}

func readTestMessage(t *testing.T, conn *websocket.Conn) serverMessage {
	t.Helper()
	var msg serverMessage
	if err := conn.ReadJSON(&msg); err != nil {
		t.Fatalf("read message: %v", err)
	}
	return msg
}

func writeTestMove(t *testing.T, conn *websocket.Conn, move string) {
	t.Helper()
	if err := conn.WriteJSON(clientMessage{Type: "move", Move: move}); err != nil {
		t.Fatalf("write move: %v", err)
	}
}

func TestWebSocketJoinWaitsForBothPlayersThenStarts(t *testing.T) {
	srv := httptest.NewServer(NewHandler(time.Minute))
	defer srv.Close()
	g := createTestGame(t, srv.URL)

	first := dialTestWS(t, srv.URL)
	defer first.Close()
	writeTestJoin(t, first, g.GameID, g.Tokens["y"])
	if msg := readTestMessage(t, first); msg.Type != "waiting" {
		t.Fatalf("first join message = %+v, want waiting", msg)
	}

	second := dialTestWS(t, srv.URL)
	defer second.Close()
	writeTestJoin(t, second, g.GameID, g.Tokens["z"])

	firstStarted := readTestMessage(t, first)
	secondStarted := readTestMessage(t, second)
	if firstStarted.Type != "started" || secondStarted.Type != "started" {
		t.Fatalf("started messages = %+v, %+v", firstStarted, secondStarted)
	}
	if firstStarted.Color == "" || secondStarted.Color == "" || firstStarted.Color == secondStarted.Color {
		t.Fatalf("colors = %q, %q; want two distinct colors", firstStarted.Color, secondStarted.Color)
	}
	if firstStarted.Status == nil || secondStarted.Status == nil {
		t.Fatalf("started messages missing status: %+v, %+v", firstStarted, secondStarted)
	}
	if firstStarted.Status.Turn != "white" || firstStarted.Status.Outcome != "*" || firstStarted.Status.FEN == "" {
		t.Fatalf("initial status = %+v", firstStarted.Status)
	}

	reconnect := dialTestWS(t, srv.URL)
	defer reconnect.Close()
	writeTestJoin(t, reconnect, g.GameID, g.Tokens["y"])
	reconnectMsg := readTestMessage(t, reconnect)
	if reconnectMsg.Type != "started" || reconnectMsg.Color != firstStarted.Color {
		t.Fatalf("reconnect message = %+v, want started with color %q", reconnectMsg, firstStarted.Color)
	}
}

func TestWebSocketMoveBroadcastsStatus(t *testing.T) {
	srv := httptest.NewServer(NewHandler(time.Minute))
	defer srv.Close()
	g := createTestGame(t, srv.URL)

	first := dialTestWS(t, srv.URL)
	defer first.Close()
	writeTestJoin(t, first, g.GameID, g.Tokens["y"])
	expectWaiting := readTestMessage(t, first)
	if expectWaiting.Type != "waiting" {
		t.Fatalf("first join message = %+v, want waiting", expectWaiting)
	}

	second := dialTestWS(t, srv.URL)
	defer second.Close()
	writeTestJoin(t, second, g.GameID, g.Tokens["z"])

	firstStarted := readTestMessage(t, first)
	secondStarted := readTestMessage(t, second)
	if firstStarted.Type != "started" || secondStarted.Type != "started" {
		t.Fatalf("started messages = %+v, %+v", firstStarted, secondStarted)
	}

	whiteConn, blackConn := first, second
	if firstStarted.Color != "white" {
		whiteConn, blackConn = second, first
	}

	// Black cannot move on white's turn, but the connection stays open.
	writeTestMove(t, blackConn, "e7e5")
	if msg := readTestMessage(t, blackConn); msg.Type != "error" || msg.Error == "" {
		t.Fatalf("wrong-turn move response = %+v, want error", msg)
	}

	writeTestMove(t, whiteConn, "e2e4")
	whiteStatus := readTestMessage(t, whiteConn)
	blackStatus := readTestMessage(t, blackConn)
	for name, msg := range map[string]serverMessage{"white": whiteStatus, "black": blackStatus} {
		if msg.Type != "status" || msg.Status == nil {
			t.Fatalf("%s move response = %+v, want status with game status", name, msg)
		}
		if msg.Status.Turn != "black" || msg.Status.LastMove != "e2e4" || msg.Status.Outcome != "*" {
			t.Fatalf("%s status after e2e4 = %+v", name, msg.Status)
		}
		if msg.Status.FEN == "" {
			t.Fatalf("%s status missing FEN: %+v", name, msg.Status)
		}
	}

	// Illegal move returns an error only to the sender.
	writeTestMove(t, blackConn, "e7e9")
	if msg := readTestMessage(t, blackConn); msg.Type != "error" || msg.Error == "" {
		t.Fatalf("illegal move response = %+v, want error", msg)
	}
}
