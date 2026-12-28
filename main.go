package main
import (
	"net/http"
	"fmt"
	"log"
	"os"
	"sync"

	"encoding/json"

	"github.com/corentings/chess/v2"
	"github.com/gorilla/websocket"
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
}
func NewKubeChess() *Kubechess {
	k := Kubechess{
		game: chess.NewGame(),
	}
	return &k;
}

func (c Kubechess) move(s string) {
	c.mu.Lock()
	defer c.mu.Unlock()

}

func (c Kubechess) gameStatus() {
	c.mu.Lock()
	defer c.mu.Unlock()

}

type ServerStatus struct
{
	running string //starting, ready, running, closed
}

type GameStatus struct
{
	turn string
	lastMove string
}

type Config struct
{
	port int64
}

var kchess Kubechess;


/* TODO
add config? (port, path to other services, etc.)

*/

var serverStatus ServerStatus

func main() {
	kchess = NewKubeChess()
	serverStatus.running = "starting"
	http.HandleFunc("/",metaHandler);
	http.HandleFunc("/ws",wsHandler)
	http.HandleFunc("/status",statusHandler);
	http.HandleFunc("/reset", resetHandler);
	http.HandleFunc("/move", moveHandler);
	log.Fatal(http.ListenAndServe(":67", nil));
}

func metaHandler(w http.ResponseWriter, r *http.Request) {
	b, err := os.ReadFile("form.html")
	b = string(b);
	fmt.Fprint(w,b)
}

var upgrader = websocket.Upgrader{
    ReadBufferSize:  1024,
    WriteBufferSize: 1024,
}

func wsHandler(w http.ResponseWriter, r *http.Request) {
	conn, err := upgrader.Upgrade(w, r, nil)
    if err != nil {
        log.Println(err)
        return
    }
	defer conn.close()
	for {
		mtype, m, err := conn.ReadMessage()
		if err != nil {
        	log.Println(err)
        	break
    	}
		sendMType := websocket.TextMessage
		sendM := "Message"
		if mtype == websocket.TextMessage {

		}
		//make reply
		err := conn.WriteMessage(sendMType, sendM)
		if err != nil {
			log.Println(err)
			break
		}
	}
}

type MessageFromClient struct {
	Move string
	Request string
}
type MessageToClient struct {
	Err string
	MoveErr string
}

func handleWSMessage(m string) {
	sendMType := websocket.TextMessage
	sendM := ""
	var decodedMessage MessageFromClient
	decodedMessage.PlayTurn = ""
	decodedMessage.Request = ""
	err := json.Unmarshal(m, &decodedMessage)
	if Move != "" {

	}
	switch Request 
	{
	case "board":
		//sendM := kchess.game....
	case "status":
		sendM := kchess.gameStatus
	default:
	}
	return sendMType, sendM
}



//reset server, check admin auth
func resetHandler(w http.ResponseWriter, r *http.Request) {

}

//get game status
func statusHandler(w http.ResponseWriter, r *http.Request) {
	//json running: true/false, other info
}

//get most recent move
//lastMoveHandler()?
func moveHandler(w http.ResponseWriter, r *http.Request) {
	b := "valid"
	if(false) { //illegal move
		b = "illegal"
	}
	if(false) { //not your turn
		b = "unable"
	}
	if(false){

	}

	move := "a move";
	b = r.Header.Values;
	/*err := kchess.move(move);
	if(err != nil) {
		b = "game error"
	}*/
	fmt.Fprint(w,b);
}