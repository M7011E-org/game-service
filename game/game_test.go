package game

import (
	"errors"
	"testing"
)

func newStartedTestGame(t *testing.T) (*Kubechess, *Player, *Player) {
	t.Helper()
	p1 := NewPlayer("player1")
	p2 := NewPlayer("player2")
	g, err := NewKubeChess([]*Player{p1, p2})
	if err != nil {
		t.Fatalf("new game: %v", err)
	}
	if err := g.Start(); err != nil {
		t.Fatalf("start game: %v", err)
	}

	c1, ok := g.ColorOf(p1)
	if !ok {
		t.Fatal("player1 has no color after start")
	}
	if c1 == White {
		return g, p1, p2
	}
	return g, p2, p1
}

func TestNewKubeChessRejectsInvalidPlayers(t *testing.T) {
	p1 := NewPlayer("p1")
	p2 := NewPlayer("p2")
	tests := []struct {
		name    string
		players []*Player
	}{
		{"no players", nil},
		{"one player", []*Player{p1}},
		{"three players", []*Player{p1, p2, NewPlayer("p3")}},
		{"nil player", []*Player{p1, nil}},
		{"same player", []*Player{p1, p1}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := NewKubeChess(tc.players); !errors.Is(err, ErrInvalidPlayers) {
				t.Fatalf("err = %v, want ErrInvalidPlayers", err)
			}
		})
	}
}

func TestGameBeforeStart(t *testing.T) {
	p1 := NewPlayer("p1")
	p2 := NewPlayer("p2")
	g, err := NewKubeChess([]*Player{p1, p2})
	if err != nil {
		t.Fatalf("new game: %v", err)
	}

	status := g.Status()
	if status != (GameStatus{}) {
		t.Fatalf("status before start = %+v, want zero value", status)
	}
	if _, err := g.Move(p1, "e2e4"); !errors.Is(err, ErrGameNotStarted) {
		t.Fatalf("move before start: err = %v, want ErrGameNotStarted", err)
	}
	if _, ok := g.ColorOf(p1); ok {
		t.Fatal("player has a color before start")
	}
}

func TestStartAssignsColorsOnce(t *testing.T) {
	p1 := NewPlayer("p1")
	p2 := NewPlayer("p2")
	g, err := NewKubeChess([]*Player{p1, p2})
	if err != nil {
		t.Fatalf("new game: %v", err)
	}
	if err := g.Start(); err != nil {
		t.Fatalf("first start: %v", err)
	}

	c1, ok1 := g.ColorOf(p1)
	c2, ok2 := g.ColorOf(p2)
	if !ok1 || !ok2 {
		t.Fatalf("colors missing after start: p1=%v p2=%v", ok1, ok2)
	}
	if (c1 != White || c2 != Black) && (c1 != Black || c2 != White) {
		t.Fatalf("colors = %q, %q; want one white and one black", c1, c2)
	}

	if err := g.Start(); err != nil {
		t.Fatalf("second start: %v", err)
	}
	c1Again, _ := g.ColorOf(p1)
	c2Again, _ := g.ColorOf(p2)
	if c1Again != c1 || c2Again != c2 {
		t.Fatalf("colors changed after second start: %q/%q -> %q/%q", c1, c2, c1Again, c2Again)
	}

	other := NewPlayer("other")
	if _, ok := g.ColorOf(other); ok {
		t.Fatal("unknown player has a color")
	}
}

func TestMoveUpdatesTurnAndLastMove(t *testing.T) {
	g, white, black := newStartedTestGame(t)

	status := g.Status()
	if status.Turn != White || status.LastMove != "" {
		t.Fatalf("initial status = %+v, want turn white and empty last move", status)
	}
	if status.FEN == "" || status.Outcome != "*" || status.Method != "NoMethod" {
		t.Fatalf("initial game info = %+v", status)
	}

	status, err := g.Move(white, "e2e4")
	if err != nil {
		t.Fatalf("white move: %v", err)
	}
	if status.Turn != Black || status.LastMove != "e2e4" {
		t.Fatalf("status after e2e4 = %+v", status)
	}
	if status.FEN == "" || status.Outcome != "*" {
		t.Fatalf("game info after e2e4 = %+v", status)
	}

	status, err = g.Move(black, "e7e5")
	if err != nil {
		t.Fatalf("black move: %v", err)
	}
	if status.Turn != White || status.LastMove != "e7e5" {
		t.Fatalf("status after e7e5 = %+v", status)
	}
}

func TestMoveRejectsWrongTurnAndUnknownPlayer(t *testing.T) {
	g, _, black := newStartedTestGame(t)

	if _, err := g.Move(black, "e7e5"); !errors.Is(err, ErrNotYourTurn) {
		t.Fatalf("black moving first: err = %v, want ErrNotYourTurn", err)
	}

	other := NewPlayer("other")
	if _, err := g.Move(other, "e2e4"); !errors.Is(err, ErrNotYourTurn) {
		t.Fatalf("other player moving: err = %v, want ErrNotYourTurn", err)
	}

	status := g.Status()
	if status.Turn != White || status.LastMove != "" {
		t.Fatalf("status changed after rejected moves: %+v", status)
	}
}

func TestMoveRejectsIllegalMoveAndInvalidNotation(t *testing.T) {
	g, white, _ := newStartedTestGame(t)

	if _, err := g.Move(white, "e2e5"); !errors.Is(err, ErrIllegalMove) {
		t.Fatalf("illegal move: err = %v, want ErrIllegalMove", err)
	}

	if _, err := g.Move(white, "not-a-move"); !errors.Is(err, ErrIllegalMove) {
		t.Fatalf("invalid notation: err = %v, want ErrIllegalMove", err)
	}

	status := g.Status()
	if status.Turn != White || status.LastMove != "" {
		t.Fatalf("status changed after illegal moves: %+v", status)
	}
}

func TestMoveRejectsAfterGameOver(t *testing.T) {
	g, white, black := newStartedTestGame(t)
	moves := []struct {
		player *Player
		move   string
	}{
		{white, "f2f3"},
		{black, "e7e5"},
		{white, "g2g4"},
		{black, "d8h4"},
	}
	for _, m := range moves {
		if _, err := g.Move(m.player, m.move); err != nil {
			t.Fatalf("move %s: %v", m.move, err)
		}
	}

	status := g.Status()
	if status.Outcome != "0-1" || status.Method != "Checkmate" {
		t.Fatalf("status after checkmate = %+v", status)
	}

	if _, err := g.Move(white, "a2a3"); !errors.Is(err, ErrGameOver) {
		t.Fatalf("move after checkmate: err = %v, want ErrGameOver", err)
	}
}
