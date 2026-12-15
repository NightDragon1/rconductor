// SPDX-FileCopyrightText: 2026 NightDragon · ShadowGhost.NET
// SPDX-License-Identifier: AGPL-3.0-or-later

package mail

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"net"
	"net/smtp"
	"strconv"
	"time"

	"github.com/NightDragon1/rconductor/internal/logging"
)

// failure is a failed delivery with its category, the port without
// STARTTLS and the certificate the server showed; the server's answer is
// not kept, it could repeat what was sent.
type failure struct {
	category string
	port     int
	cert     *x509.Certificate
}

func (f *failure) Error() string { return "mail not sent: " + f.category }

func (f *failure) result() Result {
	return Result{Category: f.category, Port: f.port, Cert: certInfo(f.cert)}
}

func fail(category string) error { return &failure{category: category} }

// resultOf turns an error of open or deliver into the result of a test.
func resultOf(err error) Result {
	var f *failure
	if errors.As(err, &f) {
		return f.result()
	}
	return Result{Category: CategoryConnect}
}

type dialSpec struct {
	host, encryption string
	port             int
	user             string
	password         logging.Secret
	// trust is TrustPublic or TrustCA with roots, or TrustPin with pin.
	trust    string
	roots    *x509.CertPool
	pin      string
	timeout  time.Duration
	deadline time.Time
}

// pinError is a certificate that is not the pinned one, or any while no
// pin is set.
type pinError struct {
	cert    *x509.Certificate
	missing bool
}

func (e *pinError) Error() string { return "certificate not pinned" }

// tlsConfig checks the certificate of the SMTP server, always: there is no
// switch to skip it (NFR-017). With trust pin the fingerprint of the
// server's certificate must be the pinned one; nothing else counts (D-217).
func (d dialSpec) tlsConfig() *tls.Config {
	c := &tls.Config{ServerName: d.host, MinVersion: tls.VersionTLS12, RootCAs: d.roots}
	if d.trust == TrustPin {
		// The chain is not checked; VerifyConnection checks the pin instead.
		c.InsecureSkipVerify = true //nolint:gosec // replaced by the pin check below (D-217)
		c.VerifyConnection = func(cs tls.ConnectionState) error {
			if len(cs.PeerCertificates) == 0 {
				return &pinError{missing: d.pin == ""}
			}
			leaf := cs.PeerCertificates[0]
			if d.pin == "" {
				return &pinError{cert: leaf, missing: true}
			}
			if Fingerprint(leaf.Raw) != d.pin {
				return &pinError{cert: leaf}
			}
			return nil
		}
	}
	return c
}

// connectCategory tells a time-out from a refused or unknown host.
func connectCategory(err error) string {
	var ne net.Error
	if errors.Is(err, context.DeadlineExceeded) || errors.As(err, &ne) && ne.Timeout() {
		return CategoryTimeout
	}
	return CategoryConnect
}

// tlsFailure names a failed handshake: a certificate of an unknown CA with
// its issuer, a certificate that is not the pinned one, or tls. The
// certificate named is always the server's own (the leaf), never a CA of
// the chain it sent: only the leaf can be pinned (FB-16, D-260).
func tlsFailure(err error) error {
	var pe *pinError
	var ua x509.UnknownAuthorityError
	var ve *tls.CertificateVerificationError
	switch {
	case connectCategory(err) == CategoryTimeout:
		return fail(CategoryTimeout)
	case errors.As(err, &pe) && pe.missing:
		return &failure{category: CategoryPinMissing, cert: pe.cert}
	case errors.As(err, &pe):
		return &failure{category: CategoryPinMismatch, cert: pe.cert}
	case errors.As(err, &ua) && errors.As(err, &ve) && len(ve.UnverifiedCertificates) > 0:
		return &failure{category: CategoryUntrusted, cert: ve.UnverifiedCertificates[0]}
	case errors.As(err, &ua):
		return &failure{category: CategoryUntrusted}
	}
	return fail(CategoryTLS)
}

// session is an SMTP connection, secured as the setup says.
type session struct {
	c    *smtp.Client
	leaf *x509.Certificate
	stop func() bool
}

func (s *session) close() {
	s.stop()
	_ = s.c.Close()
}

// open connects and secures the connection. SSL speaks TLS from the
// start; STARTTLS must be offered and succeed, else it fails as
// no_starttls and nothing goes out in plain text.
func open(ctx context.Context, d dialSpec) (*session, error) {
	addr := net.JoinHostPort(d.host, strconv.Itoa(d.port))
	dialer := &net.Dialer{Deadline: d.deadline}
	var conn net.Conn
	var err error
	if d.encryption == EncryptionSSL {
		td := &tls.Dialer{NetDialer: dialer, Config: d.tlsConfig()}
		conn, err = td.DialContext(ctx, "tcp", addr)
		if err != nil {
			var oe *net.OpError
			if errors.As(err, &oe) && oe.Op == "dial" {
				return nil, fail(connectCategory(err))
			}
			return nil, tlsFailure(err)
		}
	} else {
		conn, err = dialer.DialContext(ctx, "tcp", addr)
		if err != nil {
			return nil, fail(connectCategory(err))
		}
	}
	_ = conn.SetDeadline(d.deadline)
	stop := context.AfterFunc(ctx, func() { _ = conn.SetDeadline(time.Now()) })
	c, err := smtp.NewClient(conn, d.host)
	if err != nil {
		stop()
		_ = conn.Close()
		return nil, fail(connectCategory(err))
	}
	s := &session{c: c, stop: stop}
	if d.encryption == EncryptionSTARTTLS {
		if ok, _ := c.Extension("STARTTLS"); !ok {
			s.close()
			return nil, &failure{category: CategoryNoSTARTTLS, port: d.port}
		}
		if err := c.StartTLS(d.tlsConfig()); err != nil {
			s.close()
			return nil, tlsFailure(err)
		}
	}
	if st, ok := c.TLSConnectionState(); ok && len(st.PeerCertificates) > 0 {
		s.leaf = st.PeerCertificates[0]
	}
	return s, nil
}

// deliver sends one message; none sends in plain text and never
// authenticates.
func deliver(ctx context.Context, d dialSpec, from, to string, msg []byte) error {
	s, err := open(ctx, d)
	if err != nil {
		return err
	}
	defer s.close()
	c := s.c
	if d.user != "" && d.encryption != EncryptionNone {
		if ok, _ := c.Extension("AUTH"); !ok {
			return fail(CategoryAuth)
		}
		if err := c.Auth(smtp.PlainAuth("", d.user, string(d.password), d.host)); err != nil {
			if connectCategory(err) == CategoryTimeout {
				return fail(CategoryTimeout)
			}
			return fail(CategoryAuth)
		}
	}
	if err := c.Mail(from); err != nil {
		return fail(rejected(err))
	}
	if err := c.Rcpt(to); err != nil {
		return fail(rejected(err))
	}
	w, err := c.Data()
	if err != nil {
		return fail(rejected(err))
	}
	if _, err := w.Write(msg); err != nil {
		return fail(rejected(err))
	}
	if err := w.Close(); err != nil {
		return fail(rejected(err))
	}
	_ = c.Quit()
	return nil
}

func rejected(err error) string {
	if connectCategory(err) == CategoryTimeout {
		return CategoryTimeout
	}
	return CategoryRejected
}
