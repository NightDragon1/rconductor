// SPDX-FileCopyrightText: 2026 NightDragon · ShadowGhost.NET
// SPDX-License-Identifier: AGPL-3.0-or-later

package web

import (
	"context"
	"net"
	"net/http"
	"net/netip"
	"time"

	"github.com/NightDragon1/rconductor/internal/store"
)

const healthQueryTimeout = 2 * time.Second

// healthz answers the health check of the container (NFR-020): 200 while the
// database answers, else 503, without a body. It is only for this host;
// to anyone else the path does not exist.
func healthz(st *store.Store, notFound http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet || !fromThisHost(r) {
			notFound(w, r)
			return
		}
		ctx, cancel := context.WithTimeout(r.Context(), healthQueryTimeout)
		defer cancel()
		status := http.StatusServiceUnavailable
		if st != nil {
			var n int
			if err := st.DB.QueryRowContext(ctx, `SELECT count(*) FROM settings`).Scan(&n); err == nil {
				status = http.StatusOK
			}
		}
		w.WriteHeader(status)
	}
}

// fromThisHost: the client behind any trusted proxy is on the loopback
// address or on the address it asks, as for a panel bound to one address.
func fromThisHost(r *http.Request) bool {
	client := ClientOf(r.Context()).IP
	if client.IsLoopback() {
		return true
	}
	local, _ := r.Context().Value(http.LocalAddrContextKey).(net.Addr)
	if local == nil {
		return false
	}
	at, err := netip.ParseAddrPort(local.String())
	return err == nil && client.IsValid() && at.Addr().Unmap() == client.Unmap()
}
