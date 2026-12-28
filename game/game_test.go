package game

import (
	"errors"
	"testing"
)

func newTestGame() (*Kubechess, *Player, *Player) {
	white := NewPlayer("white")
	black := NewPlayer("black")
	return NewKubeChess(white, black), white, black
}

func TestMoveUpdatesTurnAndLastMove(t *testing.T) {
	g, white, black := newTestGame()

	status := g.Status()
	if status.Turn != "white" || status.LastMove != "" {
		t.Fatalf("initial status = %+v, want turn white and empty last move", status)
	}
	if status.FEN == "" || status.Outcome != "*" || status.Method != "NoMethod" {
		t.Fatalf("initial game info = %+v", status)
	}

	status, err := g.Move(white, "e2e4")
	if err != nil {
		t.Fatalf("white move: %v", err)
	}
	if status.Turn != "black" || status.LastMove != "e2e4" {
		t.Fatalf("status after e2e4 = %+v", status)
	}
	if status.FEN == "" || status.Outcome != "*" {
		t.Fatalf("game info after e2e4 = %+v", status)
	}

	status, err = g.Move(black, "e7e5")
	if err != nil {
		t.Fatalf("black move: %v", err)
	}
	if status.Turn != "white" || status.LastMove != "e7e5" {
		t.Fatalf("status after e7e5 = %+v", status)
	}
}

func TestMoveRejectsWrongTurnAndUnknownPlayer(t *testing.T) {
	g, white, black := newTestGame()
	_ = white

	if _, err := g.Move(black, "e7e5"); !errors.Is(err, ErrNotYourTurn) {
		t.Fatalf("black moving first: err = %v, want ErrNotYourTurn", err)
	}

	other := NewPlayer("other")
	if _, err := g.Move(other, "e2e4"); !errors.Is(err, ErrNotYourTurn) {
		t.Fatalf("other player moving: err = %v, want ErrNotYourTurn", err)
	}

	status := g.Status()
	if status.Turn != "white" || status.LastMove != "" {
		t.Fatalf("status changed after rejected moves: %+v", status)
	}
}

func TestMoveRejectsIllegalMoveAndInvalidNotation(t *testing.T) {
	g, white, _ := newTestGame()

	if _, err := g.Move(white, "e2e5"); !errors.Is(err, ErrIllegalMove) {
		t.Fatalf("illegal move: err = %v, want ErrIllegalMove", err)
	}

	if _, err := g.Move(white, "not-a-move"); !errors.Is(err, ErrIllegalMove) {
		t.Fatalf("invalid notation: err = %v, want ErrIllegalMove", err)
	}

	status := g.Status()
	if status.Turn != "white" || status.LastMove != "" {
		t.Fatalf("status changed after illegal moves: %+v", status)
	}
}

func TestMoveRejectsAfterGameOver(t *testing.T) {
	g, white, black := newTestGame()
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
