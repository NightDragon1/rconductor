module github.com/NightDragon1/rconductor/internal/rcon/testdata/reference

go 1.27.5

require (
	github.com/NightDragon1/rconductor v0.0.0
	github.com/gorcon/telnet v1.2.3
	github.com/gorcon/websocket v1.1.3
	github.com/multiplay/go-battleye v0.0.0-20171201123450-5c3fa7b6ea4c
)

require (
	github.com/coder/websocket v1.8.15 // indirect
	github.com/gorilla/websocket v1.5.1 // indirect
	golang.org/x/net v0.65.0 // indirect
)

replace github.com/NightDragon1/rconductor => ../../../..
