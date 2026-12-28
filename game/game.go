package game

import (
	"crypto/rand"
	"errors"
	"fmt"
	"sync"

	"github.com/corentings/chess/v2"
)

var (
	ErrNotYourTurn    = errors.New("not your turn")
	ErrIllegalMove    = errors.New("illegal move")
	ErrGameOver       = errors.New("game is over")
	ErrInvalidPlayers = errors.New("exactly two distinct players are required")
	ErrGameNotStarted = errors.New("game has not started")
)

type Color string

const (
	White Color = "white"
	Black Color = "black"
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
	players [2]*Player
	white *Player
	black *Player
	started bool
	game *chess.Game
	lastMove string
}
func NewKubeChess(players []*Player) (*Kubechess, error) {
	if len(players) != 2 || players[0] == nil || players[1] == nil || players[0] == players[1] {
		return nil, ErrInvalidPlayers
	}
	k := Kubechess{
		players: [2]*Player{players[0], players[1]},
	}
	return &k, nil
}

// Start performs the coin toss and assigns white and black.
func (c *Kubechess) Start() error {
	c.mu.Lock()
	defer c.mu.Unlock()

	if c.started {
		return nil
	}

	var b [1]byte
	if _, err := rand.Read(b[:]); err != nil {
		return fmt.Errorf("coin toss: %w", err)
	}

	if b[0]&1 == 0 {
		c.white, c.black = c.players[0], c.players[1]
	} else {
		c.white, c.black = c.players[1], c.players[0]
	}
	c.game = chess.NewGame()
	c.started = true
	return nil
}

// ColorOf returns the player's assigned color after the coin toss.
func (c *Kubechess) ColorOf(player *Player) (Color, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()

	if !c.started {
		return "", false
	}
	switch player {
	case c.white:
		return White, true
	case c.black:
		return Black, true
	default:
		return "", false
	}
}

// Move validates and applies a move in UCI notation for the given player.
func (c *Kubechess) Move(player *Player, move string) (GameStatus, error) {
	c.mu.Lock()
	defer c.mu.Unlock()

	if !c.started || c.game == nil {
		return c.statusLocked(), ErrGameNotStarted
	}

	var color chess.Color
	switch player {
	case c.white:
		color = chess.White
	case c.black:
		color = chess.Black
	default:
		return c.statusLocked(), ErrNotYourTurn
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

	var turn Color
	if pos := c.game.Position(); pos != nil {
		switch pos.Turn() {
		case chess.White:
			turn = White
		case chess.Black:
			turn = Black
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
	Turn     Color  `json:"turn"`
	LastMove string `json:"lastMove"`
	FEN      string `json:"fen"`
	Outcome  string `json:"outcome"`
	Method   string `json:"method"`
}
