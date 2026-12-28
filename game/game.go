package game

import (
	"errors"
	"fmt"
	"sync"

	"github.com/corentings/chess/v2"
)

var (
	ErrNotYourTurn = errors.New("not your turn")
	ErrIllegalMove = errors.New("illegal move")
	ErrGameOver    = errors.New("game is over")
)

type Player struct {
	username string
}
func NewPlayer(user string) *Player {
	if(!authorized(user)) {
		return nil;
	}
	p := Player{
		username: user,
	}
	return &p;
}
func authorized(user string) bool{
	return true;
}
type Kubechess struct {
	mu sync.Mutex
	white *Player
	black *Player
	game *chess.Game
	lastMove string
}
func NewKubeChess(white, black *Player) *Kubechess {
	k := Kubechess{
		white: white,
		black: black,
		game: chess.NewGame(),
	}
	return &k;
}

// Move validates and applies a move in UCI notation for the given player.
func (c *Kubechess) Move(player *Player, move string) (GameStatus, error) {
	c.mu.Lock()
	defer c.mu.Unlock()

	var color chess.Color
	switch player {
	case c.white:
		color = chess.White
	case c.black:
		color = chess.Black
	default:
		return c.statusLocked(), ErrNotYourTurn
	}

	if c.game == nil {
		return GameStatus{}, ErrGameOver
	}

	if c.game.Outcome() != chess.NoOutcome {
		return c.statusLocked(), ErrGameOver
	}

	if c.game.Position().Turn() != color {
		return c.statusLocked(), ErrNotYourTurn
	}

	if err := c.game.PushNotationMove(move, chess.UCINotation{}, nil); err != nil {
		return c.statusLocked(), fmt.Errorf("%w: %v", ErrIllegalMove, err)
	}

	c.lastMove = move
	return c.statusLocked(), nil
}

// Status returns the current turn and last move.
func (c *Kubechess) Status() GameStatus {
	c.mu.Lock()
	defer c.mu.Unlock()

	return c.statusLocked()
}

func (c *Kubechess) statusLocked() GameStatus {
	if c.game == nil {
		return GameStatus{}
	}

	turn := ""
	if pos := c.game.Position(); pos != nil {
		switch pos.Turn() {
		case chess.White:
			turn = "white"
		case chess.Black:
			turn = "black"
		}
	}

	return GameStatus{
		Turn:     turn,
		LastMove: c.lastMove,
		FEN:      c.game.FEN(),
		Outcome:  c.game.Outcome().String(),
		Method:   c.game.Method().String(),
	}
}

type GameStatus struct {
	Turn     string `json:"turn"`
	LastMove string `json:"lastMove"`
	FEN      string `json:"fen"`
	Outcome  string `json:"outcome"`
	Method   string `json:"method"`
}
