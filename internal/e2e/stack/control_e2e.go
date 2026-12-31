// SPDX-FileCopyrightText: 2026 NightDragon · ShadowGhost.NET
// SPDX-License-Identifier: AGPL-3.0-or-later

//go:build e2e

package main

import (
	"context"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"sync"
	"time"

	"github.com/NightDragon1/rconductor/internal/rcon/rcontest"
)

// controlEnabled tells whether this build has the control listener.
const controlEnabled = true

// startControl listens on a free local port and serves control there; it
// returns the listener's URL and a function that stops it.
func startControl(ctx context.Context, panel, o, agentAddr, root string, rust *rcontest.WebRCON) (string, func(), error) {
	var lc net.ListenConfig
	ln, err := lc.Listen(ctx, "tcp", "127.0.0.1:0")
	if err != nil {
		return "", nil, err
	}
	srv := &http.Server{Handler: control(ctx, panel, o, agentAddr, root, rust), ReadHeaderTimeout: 10 * time.Second}
	go func() { _ = srv.Serve(ln) }()
	return "http://" + ln.Addr().String(), func() { _ = srv.Close() }, nil
}

// control serves the stack's own requests of the tests. Each POST
// /pending-agent starts one more agent pairing-N that waits for approval;
// the calls run one after another, as each switches pairing by
// fingerprint on and off again. POST /rust/messages makes the Rust-like
// server send texts, GET /rust/commands lists the commands it got.
func control(ctx context.Context, panel, o, agentAddr, root string, rust *rcontest.WebRCON) http.Handler {
	var mu sync.Mutex
	n := 0
	mux := http.NewServeMux()
	mux.HandleFunc("POST /pending-agent", func(w http.ResponseWriter, _ *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		n++
		name := fmt.Sprintf("pairing-%d", n)
		admin := &client{base: panel, origin: o}
		err := admin.call(http.MethodPost, "/auth/login", map[string]string{"pseudonym": "admin", "password": adminPassword}, nil)
		if err == nil {
			err = pendingAgent(ctx, admin, agentAddr, root, name)
		}
		if err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]string{"name": name})
	})
	mux.HandleFunc("POST /rust/messages", func(w http.ResponseWriter, r *http.Request) {
		var texts []string
		if err := json.NewDecoder(r.Body).Decode(&texts); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		for _, text := range texts {
			rust.Send(0, "Generic", text)
		}
		w.WriteHeader(http.StatusNoContent)
	})
	mux.HandleFunc("GET /rust/commands", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(rust.Commands())
	})
	return mux
}
