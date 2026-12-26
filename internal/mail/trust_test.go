// SPDX-FileCopyrightText: 2026 NightDragon · ShadowGhost.NET
// SPDX-License-Identifier: AGPL-3.0-or-later

package mail

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"errors"
	"fmt"
	"math/big"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/NightDragon1/rconductor/internal/users"
)

// privateCA is a root CA of its own, as a home or company mail server
// has, and a server certificate for localhost issued by it.
type privateCA struct {
	cert *x509.Certificate
	pem  string
	leaf tls.Certificate
	// leafPEM is the server certificate alone: not a CA.
	leafPEM string
}

func newPrivateCA(t *testing.T, name string) privateCA {
	t.Helper()
	caKey, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	caTmpl := &x509.Certificate{
		SerialNumber: big.NewInt(10), Subject: pkix.Name{CommonName: name, Organization: []string{"Home Lab"}},
		NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(24 * time.Hour),
		KeyUsage:              x509.KeyUsageCertSign,
		BasicConstraintsValid: true, IsCA: true,
	}
	caDER, err := x509.CreateCertificate(rand.Reader, caTmpl, caTmpl, &caKey.PublicKey, caKey)
	if err != nil {
		t.Fatal(err)
	}
	ca, _ := x509.ParseCertificate(caDER)
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	tmpl := &x509.Certificate{
		SerialNumber: big.NewInt(11), Subject: pkix.Name{CommonName: "localhost"},
		NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(time.Hour),
		DNSNames: []string{"localhost"}, IPAddresses: []net.IP{net.ParseIP("127.0.0.1")},
		KeyUsage: x509.KeyUsageDigitalSignature, ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
		BasicConstraintsValid: true,
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, ca, &key.PublicKey, caKey)
	if err != nil {
		t.Fatal(err)
	}
	leaf, _ := x509.ParseCertificate(der)
	return privateCA{
		cert: ca, pem: string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: caDER})),
		leaf:    tls.Certificate{Certificate: [][]byte{der}, PrivateKey: key, Leaf: leaf},
		leafPEM: string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})),
	}
}

func (f *fixture) setTrust(t *testing.T, trust string, pin *string) View {
	t.Helper()
	ctx := context.Background()
	cur, err := f.svc.Get(ctx, f.admin)
	if err != nil {
		t.Fatal(err)
	}
	v, err := f.svc.Update(ctx, f.admin, Input{Trust: &trust, Pin: pin}, &cur.Version)
	if err != nil {
		t.Fatal(err)
	}
	return v
}

// TestTrustOwnCA covers FB-2 option 2 (NFR-017, D-210, D-217): a server
// certificate from a CA the panel does not know fails as untrusted and
// names the issuer; with the root CA uploaded and trust ca the mail goes
// out. The CA is audited with subject and fingerprint, never its content.
func TestTrustOwnCA(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	ca := newPrivateCA(t, "Home Lab Root CA")
	srv := startSMTP(t, ca.leaf, func(s *fakeSMTP) { s.starttls = true })
	f.set(t, srv, EncryptionSTARTTLS, true)
	// The public store knows none of it.
	f.svc.roots = x509.NewCertPool()
	res, err := f.svc.Test(ctx, f.admin, "someone@example.com")
	if err != nil || res.OK || res.Category != CategoryUntrusted || res.Cert == nil || !strings.Contains(res.Cert.Issuer, "Home Lab Root CA") {
		t.Fatalf("unknown CA = %+v %v", res, err)
	}
	if _, msgs, plain := srv.seen(); len(msgs) != 0 || contains(plain, "AUTH") {
		t.Fatalf("sent with an untrusted certificate: %q %v", msgs, plain)
	}
	// trust ca needs a CA first.
	var inv *users.InvalidError
	cur, _ := f.svc.Get(ctx, f.admin)
	if _, err := f.svc.Update(ctx, f.admin, Input{Trust: ptr(TrustCA)}, &cur.Version); !errors.As(err, &inv) {
		t.Errorf("trust ca without a CA: %v", err)
	}
	v, err := f.svc.SetCA(ctx, f.admin, ca.pem, nil)
	if err != nil || v.CA == nil || v.CA.SHA256 != Fingerprint(ca.cert.Raw) || !strings.Contains(v.CA.Subject, "Home Lab Root CA") ||
		!v.CA.NotAfter.Equal(ca.cert.NotAfter) {
		t.Fatalf("set CA = %+v %v", v.CA, err)
	}
	if v.Trust != TrustPublic {
		t.Errorf("trust changed with the CA: %s", v.Trust)
	}
	if v := f.setTrust(t, TrustCA, nil); v.Trust != TrustCA {
		t.Fatalf("trust = %s", v.Trust)
	}
	res, err = f.svc.Test(ctx, f.admin, "someone@example.com")
	if err != nil || !res.OK {
		t.Fatalf("own CA = %+v %v", res, err)
	}
	// With trust ca only the own CA counts: a certificate the public
	// store trusts is refused.
	other := startSMTP(t, f.cert, func(s *fakeSMTP) { s.starttls = true })
	f.svc.roots = f.roots
	f.set(t, other, EncryptionSTARTTLS, true)
	if res, _ := f.svc.Test(ctx, f.admin, "someone@example.com"); res.OK || res.Category != CategoryUntrusted {
		t.Errorf("public certificate with trust ca = %+v", res)
	}
	// The CA cannot go while trust is ca.
	if _, err := f.svc.SetCA(ctx, f.admin, "", nil); !errors.As(err, &inv) {
		t.Errorf("CA removed while in use: %v", err)
	}
	if n := f.count(t, `SELECT count(*) FROM audit_log WHERE action = 'settings.smtp.ca' AND result = 'ok' AND payload LIKE ? AND payload LIKE ?`,
		"%"+Fingerprint(ca.cert.Raw)+"%", "%Home Lab Root CA%"); n != 1 {
		t.Errorf("audited CA = %d", n)
	}
	if n := f.count(t, `SELECT count(*) FROM audit_log WHERE action = 'settings.smtp.update' AND payload LIKE '%"trust"%'`); n != 1 {
		t.Errorf("audited trust changes = %d", n)
	}
	body := strings.Split(ca.pem, "\n")[1]
	if n := f.count(t, `SELECT count(*) FROM audit_log WHERE payload LIKE '%BEGIN CERTIFICATE%' OR payload LIKE ?`, "%"+body+"%"); n != 0 {
		t.Error("the certificate is in the audit")
	}
	if logs := f.logs.String(); strings.Contains(logs, "BEGIN CERTIFICATE") || strings.Contains(logs, body) {
		t.Error("the certificate is in the log")
	}
}

// TestTrustPin covers FB-2 option 4 (NFR-017, D-217): without a pin the
// first connection names the fingerprint and sends nothing; once it is
// confirmed the mail goes out; another certificate later fails as
// pin_mismatch before user and password leave.
func TestTrustPin(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	srv := startSMTP(t, f.cert, func(s *fakeSMTP) { s.ssl = true })
	f.set(t, srv, EncryptionSSL, true)
	f.svc.roots = x509.NewCertPool()
	f.setTrust(t, TrustPin, nil)
	want := Fingerprint(f.cert.Certificate[0])
	res, err := f.svc.Probe(ctx, f.admin)
	if err != nil || res.OK || res.Category != CategoryPinMissing || res.Cert == nil || res.Cert.SHA256 != want {
		t.Fatalf("probe without a pin = %+v %v", res, err)
	}
	if res, _ := f.svc.Test(ctx, f.admin, "someone@example.com"); res.Category != CategoryPinMissing || res.Cert == nil {
		t.Errorf("test without a pin = %+v", res)
	}
	if cmds, msgs, _ := srv.seen(); len(msgs) != 0 || contains(cmds, "AUTH") || contains(cmds, "MAIL") {
		t.Fatalf("sent before the pin: %v %q", cmds, msgs)
	}
	// Confirmed as plain hex without colons, shown with them.
	plainHex := strings.ToLower(strings.ReplaceAll(want, ":", ""))
	var inv *users.InvalidError
	cur, _ := f.svc.Get(ctx, f.admin)
	for _, bad := range []string{"AB:CD", strings.Repeat("Z", 64), plainHex + "00", "<script>"} {
		if _, err := f.svc.Update(ctx, f.admin, Input{Pin: ptr(bad)}, &cur.Version); !errors.As(err, &inv) {
			t.Errorf("pin %.20q: %v", bad, err)
		}
	}
	if v := f.setTrust(t, TrustPin, &plainHex); v.Pin != want {
		t.Fatalf("pin = %q, want %q", v.Pin, want)
	}
	if res, err := f.svc.Probe(ctx, f.admin); err != nil || !res.OK || res.Cert == nil || res.Cert.SHA256 != want {
		t.Errorf("probe with the pin = %+v %v", res, err)
	}
	if res, err := f.svc.Test(ctx, f.admin, "someone@example.com"); err != nil || !res.OK {
		t.Fatalf("test with the pin = %+v %v", res, err)
	}
	if _, msgs, _ := srv.seen(); len(msgs) != 1 {
		t.Fatalf("messages = %d", len(msgs))
	}
	// The server shows another certificate: refused before AUTH.
	other, _ := certFor(t)
	moved := startSMTP(t, other, func(s *fakeSMTP) { s.ssl = true })
	f.set(t, moved, EncryptionSSL, true)
	res, err = f.svc.Test(ctx, f.admin, "someone@example.com")
	if err != nil || res.Category != CategoryPinMismatch || res.Cert == nil || res.Cert.SHA256 != Fingerprint(other.Certificate[0]) {
		t.Fatalf("other certificate = %+v %v", res, err)
	}
	if cmds, _, _ := moved.seen(); contains(cmds, "AUTH") || contains(cmds, "MAIL") {
		t.Errorf("credentials went to another certificate: %v", cmds)
	}
	if n := f.count(t, `SELECT count(*) FROM audit_log WHERE action = 'settings.smtp.update' AND payload LIKE ?`, "%pin_sha256%"+want+"%"); n != 1 {
		t.Errorf("audited pin = %d", n)
	}
	// Only the RCON admin probes; probe counts to the test mail limit.
	if _, err := f.svc.Probe(ctx, f.sa); !errors.Is(err, users.ErrForbidden) {
		t.Errorf("server admin probes: %v", err)
	}
	limited := false
	for range DefaultTestPerMinute + 1 {
		if _, err := f.svc.Probe(ctx, f.admin); errors.Is(err, ErrRateLimited) {
			limited = true
		}
	}
	if !limited {
		t.Error("probe is not rate limited")
	}
}

// TestNoSTARTTLSNamesPort covers FB-2: a server without STARTTLS is named
// with its port, and nothing goes out in plain text.
func TestNoSTARTTLSNamesPort(t *testing.T) {
	f := newFixture(t)
	srv := startSMTP(t, f.cert, func(*fakeSMTP) {})
	f.set(t, srv, EncryptionSTARTTLS, true)
	res, err := f.svc.Test(context.Background(), f.admin, "someone@example.com")
	if err != nil || res.Category != CategoryNoSTARTTLS || res.Port != srv.port() {
		t.Fatalf("no STARTTLS = %+v %v", res, err)
	}
	if _, _, plain := srv.seen(); contains(plain, "AUTH") || contains(plain, "MAIL") {
		t.Errorf("plain text: %v", plain)
	}
}

// TestCAInputRefused covers the abuse cases of the CA (D-217): only the
// RCON admin, one parseable CA certificate of at most 64 KiB, and a
// confirmed fingerprint must match.
func TestCAInputRefused(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	ca := newPrivateCA(t, "Home Lab Root CA")
	if _, err := f.svc.SetCA(ctx, f.sa, ca.pem, nil); !errors.Is(err, users.ErrForbidden) {
		t.Errorf("server admin: %v", err)
	}
	big := ca.pem + strings.Repeat("#", 64<<10)
	wrong := "AB" + strings.Repeat(":AB", 31)
	var inv *users.InvalidError
	for name, in := range map[string]struct {
		pem string
		sha *string
	}{
		"not a CA":          {ca.leafPEM, nil},
		"two certificates":  {ca.pem + ca.pem, nil},
		"no certificate":    {"hello", nil},
		"broken":            {"-----BEGIN CERTIFICATE-----\nAAAA\n-----END CERTIFICATE-----\n", nil},
		"a key":             {"-----BEGIN PRIVATE KEY-----\nAAAA\n-----END PRIVATE KEY-----\n", nil}, // secret-scan: allow (a dummy block, no key)
		"too large":         {big, nil},
		"other fingerprint": {ca.pem, &wrong},
	} {
		if _, err := f.svc.SetCA(ctx, f.admin, in.pem, in.sha); !errors.As(err, &inv) {
			t.Errorf("%s: %v", name, err)
		}
	}
	fp := strings.ToLower(Fingerprint(ca.cert.Raw))
	if v, err := f.svc.SetCA(ctx, f.admin, ca.pem, &fp); err != nil || v.CA == nil {
		t.Fatalf("matching fingerprint: %+v %v", v, err)
	}
	if v, err := f.svc.SetCA(ctx, f.admin, "", nil); err != nil || v.CA != nil {
		t.Errorf("remove: %+v %v", v, err)
	}
	if n := f.count(t, `SELECT count(*) FROM audit_log WHERE action = 'settings.smtp.ca' AND result = 'denied'`); n != 1 {
		t.Errorf("audited refusal = %d", n)
	}
}

// TestFetchCA covers FB-2 option 3 (D-217): https only, the certificate is
// shown and nothing is stored; a redirect to another host, a too large
// answer and a certificate that is no CA are refused.
func TestFetchCA(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	ca := newPrivateCA(t, "Fetched Root CA")
	mux := http.NewServeMux()
	mux.HandleFunc("/ca.pem", func(w http.ResponseWriter, _ *http.Request) { _, _ = fmt.Fprint(w, ca.pem) })
	mux.HandleFunc("/ca.der", func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write(ca.cert.Raw) })
	mux.HandleFunc("/leaf.pem", func(w http.ResponseWriter, _ *http.Request) { _, _ = fmt.Fprint(w, ca.leafPEM) })
	mux.HandleFunc("/big", func(w http.ResponseWriter, _ *http.Request) { _, _ = fmt.Fprint(w, ca.pem+strings.Repeat("#", 64<<10)) })
	mux.HandleFunc("/missing", http.NotFound)
	srv := httptest.NewUnstartedServer(mux)
	srv.TLS = &tls.Config{Certificates: []tls.Certificate{f.cert}}
	srv.StartTLS()
	t.Cleanup(srv.Close)
	port := srv.Listener.Addr().(*net.TCPAddr).Port
	base := fmt.Sprintf("https://127.0.0.1:%d", port)
	mux.HandleFunc("/same", func(w http.ResponseWriter, r *http.Request) { http.Redirect(w, r, "/ca.pem", http.StatusFound) })
	mux.HandleFunc("/away", func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, fmt.Sprintf("https://localhost:%d/ca.pem", port), http.StatusFound)
	})

	got, err := f.svc.FetchCA(ctx, f.admin, base+"/ca.pem")
	if err != nil || got.Cert.SHA256 != Fingerprint(ca.cert.Raw) || got.PEM != ca.pem {
		t.Fatalf("fetch = %+v %v", got, err)
	}
	if v, _ := f.svc.Get(ctx, f.admin); v.CA != nil {
		t.Error("fetch stored the CA")
	}
	if got, err := f.svc.FetchCA(ctx, f.admin, base+"/same"); err != nil || got.Cert.SHA256 != Fingerprint(ca.cert.Raw) {
		t.Errorf("redirect on the same host = %+v %v", got, err)
	}
	if got, err := f.svc.FetchCA(ctx, f.admin, base+"/ca.der"); err != nil || got.PEM != ca.pem {
		t.Errorf("DER = %+v %v", got, err)
	}
	var inv *users.InvalidError
	for _, bad := range []string{
		fmt.Sprintf("http://127.0.0.1:%d/ca.pem", port), "ftp://example.org/ca.pem", "https://", "not a url",
		fmt.Sprintf("https://user:pw@127.0.0.1:%d/ca.pem", port),
		base + "/away", base + "/big", base + "/leaf.pem", base + "/missing",
	} {
		f.svc.testers = map[string]*window{}
		if _, err := f.svc.FetchCA(ctx, f.admin, bad); !errors.As(err, &inv) {
			t.Errorf("%s: %v", bad, err)
		}
	}
	if n := f.count(t, `SELECT count(*) FROM audit_log WHERE action = 'settings.smtp.ca_fetch' AND result = 'ok' AND payload LIKE ?`, "%127.0.0.1%"); n < 1 {
		t.Errorf("audited fetches = %d", n)
	}
	if _, err := f.svc.FetchCA(ctx, f.sa, base+"/ca.pem"); !errors.Is(err, users.ErrForbidden) {
		t.Errorf("server admin fetches: %v", err)
	}
	f.svc.testers = map[string]*window{}
	limited := false
	for range DefaultTestPerMinute + 1 {
		if _, err := f.svc.FetchCA(ctx, f.admin, base+"/ca.pem"); errors.Is(err, ErrRateLimited) {
			limited = true
		}
	}
	if !limited {
		t.Error("fetch is not rate limited")
	}
	// The confirmed fingerprint stores the fetched CA.
	fp := got.Cert.SHA256
	if v, err := f.svc.SetCA(ctx, f.admin, got.PEM, &fp); err != nil || v.CA == nil || v.CA.SHA256 != fp {
		t.Errorf("confirm = %+v %v", v, err)
	}
}

// TestF177RefusedFetchIsAudited: a refused download of a CA leaves an
// audit entry with the host, and subject and fingerprint once a
// certificate was read (D-226); a malformed URL is refused before any
// download and counts as well.
func TestF177RefusedFetchIsAudited(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	ca := newPrivateCA(t, "Refused Root CA")
	mux := http.NewServeMux()
	mux.HandleFunc("/leaf.pem", func(w http.ResponseWriter, _ *http.Request) { _, _ = fmt.Fprint(w, ca.leafPEM) })
	mux.HandleFunc("/missing", http.NotFound)
	srv := httptest.NewUnstartedServer(mux)
	srv.TLS = &tls.Config{Certificates: []tls.Certificate{f.cert}}
	srv.StartTLS()
	t.Cleanup(srv.Close)
	port := srv.Listener.Addr().(*net.TCPAddr).Port
	mux.HandleFunc("/away", func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, fmt.Sprintf("https://localhost:%d/x", port), http.StatusFound)
	})
	base := fmt.Sprintf("https://127.0.0.1:%d", port)
	for _, path := range []string{"/missing", "/away", "/leaf.pem"} {
		if _, err := f.svc.FetchCA(ctx, f.admin, base+path); err == nil {
			t.Fatalf("%s accepted", path)
		}
	}
	if _, err := f.svc.FetchCA(ctx, f.admin, "http://127.0.0.1/ca.pem"); err == nil {
		t.Fatal("http accepted")
	}
	if n := f.count(t, `SELECT count(*) FROM audit_log WHERE action = 'settings.smtp.ca_fetch' AND result = 'denied' AND payload LIKE '%127.0.0.1%'`); n != 4 {
		t.Errorf("audited refusals = %d, want 4", n)
	}
	leaf, _ := pem.Decode([]byte(ca.leafPEM))
	if n := f.count(t, `SELECT count(*) FROM audit_log WHERE action = 'settings.smtp.ca_fetch' AND result = 'denied' AND payload LIKE ?`, "%"+Fingerprint(leaf.Bytes)+"%"); n != 1 {
		t.Errorf("refused certificate without its fingerprint: %d", n)
	}
}
