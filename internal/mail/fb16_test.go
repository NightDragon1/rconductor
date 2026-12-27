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
	"math/big"
	"net"
	"strings"
	"testing"
	"time"
)

// fullChain is a private root, an intermediate and a server certificate
// with SAN; the relay shows all three, as a mail relay behind a company CA
// does.
type fullChain struct {
	rootPEM string
	root    *x509.Certificate
	server  tls.Certificate
	leaf    *x509.Certificate
}

func newFullChain(t *testing.T) fullChain {
	t.Helper()
	issue := func(tmpl, parent *x509.Certificate, parentKey *ecdsa.PrivateKey) (*x509.Certificate, *ecdsa.PrivateKey) {
		key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
		if err != nil {
			t.Fatal(err)
		}
		if parent == nil {
			parent, parentKey = tmpl, key
		}
		der, err := x509.CreateCertificate(rand.Reader, tmpl, parent, &key.PublicKey, parentKey)
		if err != nil {
			t.Fatal(err)
		}
		c, err := x509.ParseCertificate(der)
		if err != nil {
			t.Fatal(err)
		}
		return c, key
	}
	ca := func(serial int64, name string) *x509.Certificate {
		return &x509.Certificate{
			SerialNumber: big.NewInt(serial), Subject: pkix.Name{CommonName: name},
			NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(24 * time.Hour),
			KeyUsage: x509.KeyUsageCertSign, BasicConstraintsValid: true, IsCA: true,
		}
	}
	root, rootKey := issue(ca(20, "Chain Root CA"), nil, nil)
	inter, interKey := issue(ca(21, "Chain Intermediate CA"), root, rootKey)
	leaf, leafKey := issue(&x509.Certificate{
		SerialNumber: big.NewInt(22), Subject: pkix.Name{CommonName: "relay"},
		NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(time.Hour),
		DNSNames: []string{"localhost"}, IPAddresses: []net.IP{net.ParseIP("127.0.0.1")},
		KeyUsage: x509.KeyUsageDigitalSignature, ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
		BasicConstraintsValid: true,
	}, inter, interKey)
	return fullChain{
		rootPEM: string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: root.Raw})),
		root:    root,
		server:  tls.Certificate{Certificate: [][]byte{leaf.Raw, inter.Raw, root.Raw}, PrivateKey: leafKey, Leaf: leaf},
		leaf:    leaf,
	}
}

// TestFB16FullChain covers FB-16 (AUTH-012, NFR-017, D-260): a relay that
// shows root, intermediate and server certificate is trusted with its own
// root CA uploaded and trust ca, for the test mail and the real mail
// alike; an untrusted result names the server's own certificate, so a pin
// confirmed from it matches the next connection.
func TestFB16FullChain(t *testing.T) {
	for _, enc := range []string{EncryptionSTARTTLS, EncryptionSSL} {
		t.Run(enc, func(t *testing.T) {
			f := newFixture(t)
			ctx := context.Background()
			ch := newFullChain(t)
			srv := startSMTP(t, ch.server, func(s *fakeSMTP) { s.starttls, s.ssl = enc == EncryptionSTARTTLS, enc == EncryptionSSL })
			f.set(t, srv, enc, true)
			f.svc.roots = x509.NewCertPool()
			leaf := Fingerprint(ch.leaf.Raw)

			res, err := f.svc.Test(ctx, f.admin, "someone@example.com")
			if err != nil || res.Category != CategoryUntrusted || res.Cert == nil {
				t.Fatalf("unknown chain = %+v %v", res, err)
			}
			if res.Cert.SHA256 != leaf {
				t.Errorf("untrusted names %q, want the server certificate", res.Cert.Subject)
			}

			if _, err := f.svc.SetCA(ctx, f.admin, ch.rootPEM, nil); err != nil {
				t.Fatal(err)
			}
			f.setTrust(t, TrustCA, nil)
			if res, err := f.svc.Test(ctx, f.admin, "someone@example.com"); err != nil || !res.OK {
				t.Fatalf("test mail with trust ca = %+v %v", res, err)
			}
			if c := f.svc.SendEmailConfirm(ctx, f.admin.Actor.ID, "someone@example.com", "boss", "https://panel/confirm-email#t", time.Now()); c != "" {
				t.Fatalf("confirmation mail with trust ca = %s", c)
			}
			if res, err := f.svc.Probe(ctx, f.admin); err != nil || !res.OK || res.Cert == nil || res.Cert.SHA256 != leaf {
				t.Errorf("probe with trust ca = %+v %v", res, err)
			}
			if strings.Contains(f.logs.String(), CategoryPinMismatch) {
				t.Error("pin_mismatch with trust ca")
			}

			// The pin is the server's certificate: the next mail goes out.
			f.setTrust(t, TrustPin, &res.Cert.SHA256)
			if c := f.svc.SendEmailConfirm(ctx, f.admin.Actor.ID, "someone@example.com", "boss", "https://panel/confirm-email#t", time.Now()); c != "" {
				t.Errorf("confirmation mail with the pin from untrusted = %s", c)
			}
		})
	}
}
