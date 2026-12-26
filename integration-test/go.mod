module game-service-integration-test

go 1.25.4

require (
	github.com/M7011E-org/game-service v0.0.0
	github.com/gorilla/websocket v1.5.3
	matchmaking v0.0.0
)

replace (
	github.com/M7011E-org/game-service => ..
	matchmaking => ../../matchmaking-service
)
